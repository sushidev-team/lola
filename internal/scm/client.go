// Package scm observes GitHub PR/CI state via the gh CLI (PLAN P1.7).
//
// It is a pure request/fact layer: one gh invocation per call, no internal
// polling loops — the daemon owns cadence — and no status derivation: PR
// facts feed internal/state.DeriveDelivery, the single delivery-axis
// derivation Lola uses everywhere (caps, reactions, reconcile, TUI). scm
// stays a leaf below internal/state, so it must never import it.
//
// JSON assumptions (verified against gh 2.x `pr list --json`):
//   - Output is a top-level JSON array of PR objects; `[]` when the branch
//     has no PR (gh exits 0 in that case).
//   - `state` is upper-case: OPEN | CLOSED | MERGED.
//   - `mergeable` is upper-case GraphQL enum: MERGEABLE | CONFLICTING |
//     UNKNOWN; passed through untouched.
//   - `reviewDecision` is APPROVED | CHANGES_REQUESTED | REVIEW_REQUIRED, or
//     "" when the repo requires no review; passed through untouched.
//   - `statusCheckRollup` is an array mixing two GraphQL types:
//     CheckRun{status: QUEUED|IN_PROGRESS|COMPLETED|WAITING|REQUESTED|PENDING,
//     conclusion: SUCCESS|FAILURE|NEUTRAL|SKIPPED|CANCELLED|TIMED_OUT|
//     ACTION_REQUIRED|STARTUP_FAILURE|STALE (set once COMPLETED)} and
//     StatusContext{state: SUCCESS|FAILURE|ERROR|PENDING|EXPECTED}.
//     It is `[]` (or null) when the PR has no checks and no commit statuses.
package scm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// PR is the observed state of one pull request. The JSON tags are for lola's
// own persistence (internal/session snapshots), not for gh output — gh JSON
// is decoded via the unexported prRow.
type PR struct {
	MergedAt       time.Time `json:"merged_at,omitempty"`
	ClosedAt       time.Time `json:"closed_at,omitempty"`
	Number         int       `json:"number"`
	URL            string    `json:"url"`
	State          string    `json:"state"` // OPEN | CLOSED | MERGED
	IsDraft        bool      `json:"is_draft"`
	Mergeable      string    `json:"mergeable"`       // MERGEABLE | CONFLICTING | UNKNOWN
	ReviewDecision string    `json:"review_decision"` // APPROVED | CHANGES_REQUESTED | REVIEW_REQUIRED | ""
	ChecksState    string    `json:"checks_state"`    // pass | fail | pending | none
	// HeadSHA / BaseRef pin WHICH commit the facts above describe and what the
	// PR merges into. The merge queue needs both: it merges only the exact head
	// it judged (`--match-head-commit`), and only into the default branch.
	HeadSHA string `json:"head_sha,omitempty"`
	BaseRef string `json:"base_ref,omitempty"`
	BaseSHA string `json:"base_sha,omitempty"` // base commit observed with the PR; specialist evidence pins both sides
	// Checks is the per-check breakdown ChecksState was rolled up from, kept so
	// the daemon can re-judge the PR against the base branch's REQUIRED checks
	// (ApplyRequired). nil for facts that predate the field: ApplyRequired then
	// leaves ChecksState as it was.
	Checks []Check `json:"checks,omitempty"`
	// Fresh facts for unattended delivery. A session restored from disk
	// must observe the PR again before it can rely on these.
	RepositoryHead string   `json:"-"` // head branch confirmed in the base repository
	ReviewKnown    bool     `json:"-"` // an explicit null means no review required
	SuccessfulCI   []string `json:"-"` // completed jobs, excluding skipped checks and status posts
}

// Client shells out to the gh CLI. GhBin is the binary to invoke; empty means
// resolve "gh" via LookPath (launchd contexts should set an absolute path).
//
// loginOnce/login/loginErr memoize AuthedLogin (see reviewpost.go) so the
// self-feedback filter costs at most ONE `gh api user` exec for the process
// lifetime — the "no new per-cycle gh exec" invariant. A Client therefore
// carries a sync.Once and must only ever be used through a pointer (all
// construction sites already do: &scm.Client{}).
type Client struct {
	GhBin string

	loginOnce sync.Once
	login     string
	loginErr  error
}

// prRow mirrors the gh JSON field names requested via --json.
type prRow struct {
	MergedAt          time.Time       `json:"mergedAt"`
	ClosedAt          time.Time       `json:"closedAt"`
	Number            int             `json:"number"`
	URL               string          `json:"url"`
	State             string          `json:"state"`
	IsDraft           bool            `json:"isDraft"`
	Mergeable         string          `json:"mergeable"`
	ReviewDecision    json.RawMessage `json:"reviewDecision"`
	HeadRefName       string          `json:"headRefName"`
	IsCrossRepository *bool           `json:"isCrossRepository"`
	StatusCheckRollup []rollupEntry   `json:"statusCheckRollup"`
	HeadRefOid        string          `json:"headRefOid"`
	BaseRefName       string          `json:"baseRefName"`
	BaseRefOid        string          `json:"baseRefOid"`
}

// rollupEntry accepts both statusCheckRollup shapes: StatusContext carries
// `state`; CheckRun carries `status` (+ `conclusion` once COMPLETED).
type rollupEntry struct {
	Name       string `json:"name"`       // CheckRun
	Context    string `json:"context"`    // StatusContext
	State      string `json:"state"`      // StatusContext
	Status     string `json:"status"`     // CheckRun lifecycle
	Conclusion string `json:"conclusion"` // CheckRun result (when COMPLETED)
}

// The general rollup intentionally buckets unknown and skipped values
// permissively. Unattended delivery needs affirmative, unambiguous success
// on this revision. A stale success alongside a skipped rerun is insufficient.
func successfulCI(entries []rollupEntry) []string {
	var passed []string
	skipped := map[string]bool{}
	for _, e := range entries {
		if e.Context != "" {
			// Status posts are never evidence that a job ran.
			if e.Name != "" || !IsLolaContext(e.Context) && e.State != "SUCCESS" {
				return nil
			}
			continue
		}
		if strings.TrimSpace(e.Name) == "" || e.Status != "COMPLETED" || e.State != "" {
			return nil
		}
		switch e.Conclusion {
		case "SUCCESS":
			if !IsLolaContext(e.Name) {
				passed = append(passed, e.Name)
			}
		case "SKIPPED", "NEUTRAL":
			skipped[e.Name] = true
		default:
			return nil
		}
	}
	return slices.DeleteFunc(passed, func(name string) bool { return skipped[name] })
}

// PRForBranch returns the most recent PR for branch in repo ("owner/name"),
// or (nil, nil) when the branch has no PR at all. --state all means merged
// and closed PRs are found too; with --limit 1 gh returns the most recently
// created PR first, which is the one Lola cares about. Any gh failure returns
// an error — callers must never conflate "could not check" with "no PR".
func (c *Client) PRForBranch(ctx context.Context, repo, branch string) (*PR, error) {
	bin, err := c.resolveBin()
	if err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, bin, "pr", "list",
		"--repo", repo, "--head", branch, "--state", "all", "--limit", "1",
		"--json", "number,url,state,isDraft,mergeable,reviewDecision,statusCheckRollup,headRefOid,baseRefName,baseRefOid,mergedAt,closedAt,headRefName,isCrossRepository",
	).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("gh pr list --repo %s --head %s: %w: %s",
				repo, branch, err, bytes.TrimSpace(ee.Stderr))
		}
		return nil, fmt.Errorf("gh pr list --repo %s --head %s: %w", repo, branch, err)
	}
	var rows []prRow
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("gh pr list --repo %s --head %s: bad output: %w", repo, branch, err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	r := rows[0]
	var review, repositoryHead string
	if r.ReviewDecision != nil && json.Unmarshal(r.ReviewDecision, &review) != nil {
		return nil, errors.New("invalid PR review decision")
	}
	if r.IsCrossRepository != nil && !*r.IsCrossRepository {
		repositoryHead = r.HeadRefName
	}
	return &PR{
		MergedAt:       r.MergedAt,
		ClosedAt:       r.ClosedAt,
		Number:         r.Number,
		URL:            r.URL,
		State:          r.State,
		IsDraft:        r.IsDraft,
		Mergeable:      r.Mergeable,
		ReviewDecision: review,
		ReviewKnown:    r.ReviewDecision != nil,
		RepositoryHead: repositoryHead,
		SuccessfulCI:   successfulCI(r.StatusCheckRollup),
		ChecksState:    checksState(r.StatusCheckRollup),
		HeadSHA:        r.HeadRefOid,
		BaseRef:        r.BaseRefName,
		BaseSHA:        r.BaseRefOid,
		Checks:         rollupChecks(r.StatusCheckRollup),
	}, nil
}

// OpenPR is one open pull request as the PR picker needs it: identity, head
// branch, CI/review/mergeability facts (via the shared checksState), and a
// fork flag (the head is a different owner than the base repo) so the caller can
// refuse push-back tracking on forks. The caller derives any status word from
// these facts (internal/state.DeriveDelivery) — scm ships facts only.
type OpenPR struct {
	Number    int
	Title     string
	Author    string
	Branch    string // headRefName
	IsDraft   bool
	IsFork    bool
	Checks    string // pass | fail | pending | none
	Review    string // APPROVED | CHANGES_REQUESTED | REVIEW_REQUIRED | ""
	Mergeable string // MERGEABLE | CONFLICTING | UNKNOWN
	URL       string
	UpdatedAt string // RFC3339, gh's updatedAt
}

// openPRRow mirrors the wider gh JSON the picker requests.
type openPRRow struct {
	Number            int           `json:"number"`
	Title             string        `json:"title"`
	URL               string        `json:"url"`
	IsDraft           bool          `json:"isDraft"`
	Mergeable         string        `json:"mergeable"`
	ReviewDecision    string        `json:"reviewDecision"`
	StatusCheckRollup []rollupEntry `json:"statusCheckRollup"`
	HeadRefName       string        `json:"headRefName"`
	UpdatedAt         string        `json:"updatedAt"`
	Author            struct {
		Login string `json:"login"`
	} `json:"author"`
	HeadRepositoryOwner struct {
		Login string `json:"login"`
	} `json:"headRepositoryOwner"`
}

// ListOpenPRs returns every open PR in repo ("owner/name") for the picker, newest
// updates first (gh's default order). Any gh failure returns an error — a caller
// must never conflate "could not list" with "no open PRs".
func (c *Client) ListOpenPRs(ctx context.Context, repo string) ([]OpenPR, error) {
	bin, err := c.resolveBin()
	if err != nil {
		return nil, err
	}
	out, err := exec.CommandContext(ctx, bin, "pr", "list",
		"--repo", repo, "--state", "open", "--limit", "50",
		"--json", "number,title,url,isDraft,mergeable,reviewDecision,statusCheckRollup,headRefName,updatedAt,author,headRepositoryOwner",
	).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("gh pr list --repo %s --state open: %w: %s", repo, err, bytes.TrimSpace(ee.Stderr))
		}
		return nil, fmt.Errorf("gh pr list --repo %s --state open: %w", repo, err)
	}
	var rows []openPRRow
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("gh pr list --repo %s --state open: bad output: %w", repo, err)
	}
	owner := repoOwner(repo)
	prs := make([]OpenPR, 0, len(rows))
	for _, r := range rows {
		prs = append(prs, OpenPR{
			Number:    r.Number,
			Title:     r.Title,
			Author:    r.Author.Login,
			Branch:    r.HeadRefName,
			IsDraft:   r.IsDraft,
			IsFork:    r.HeadRepositoryOwner.Login != "" && owner != "" && !strings.EqualFold(r.HeadRepositoryOwner.Login, owner),
			Checks:    checksState(r.StatusCheckRollup),
			Review:    r.ReviewDecision,
			Mergeable: r.Mergeable,
			URL:       r.URL,
			UpdatedAt: r.UpdatedAt,
		})
	}
	return prs, nil
}

// repoOwner returns the owner segment of an "owner/name" repo, or "" if malformed.
func repoOwner(repo string) string {
	if i := strings.IndexByte(repo, '/'); i > 0 {
		return repo[:i]
	}
	return ""
}

// checksState collapses a statusCheckRollup array to pass|fail|pending|none.
// Priority: any failure-ish entry → "fail"; else any pending-ish → "pending";
// else (all success-ish: SUCCESS, NEUTRAL, SKIPPED) → "pass"; empty → "none".
// The failure bucket extends the spec's FAILURE/ERROR with gh's other
// terminal-bad conclusions (TIMED_OUT, CANCELLED, ACTION_REQUIRED,
// STARTUP_FAILURE) so a timed-out check never reads as "pass".
//
// lola's OWN commit statuses (IsLolaContext) are left out: they are the
// review's verdict, not CI, and counting them would turn a review's findings
// into a ci_failed reaction that asks the worker to "fix CI".
func checksState(rollup []rollupEntry) string {
	return ChecksStateAmong(rollupChecks(rollup), nil)
}

// rollupChecks flattens the rollup into named, bucketed checks.
func rollupChecks(rollup []rollupEntry) []Check {
	if len(rollup) == 0 {
		return []Check{} // observed empty, distinct from legacy facts without a breakdown
	}
	out := make([]Check, 0, len(rollup))
	for _, e := range rollup {
		name := e.Name
		s := e.State // StatusContext
		if e.Context != "" {
			name = e.Context
		}
		if s == "" { // CheckRun: in-flight status until COMPLETED, then conclusion
			if e.Status != "" && e.Status != "COMPLETED" {
				s = e.Status
			} else {
				s = e.Conclusion
			}
		}
		out = append(out, Check{Name: name, Bucket: checkBucket(s)})
	}
	return out
}
