package daemon

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sushidev-team/lola/hubproto"
	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/runtime"
	"github.com/sushidev-team/lola/internal/scm"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/state"
	"github.com/sushidev-team/lola/internal/work"
)

var workSHA = regexp.MustCompile(`^[a-f0-9]{40}$`)

// Neither a branch prefix nor an approved PR is a Work delivery grant.
// Verify the launch receipt against the live project and owned session.
func (d *Daemon) workDelivery(s session.Session) (work.Delivery, bool) {
	return d.workGrant(s, false)
}

func (d *Daemon) workGrant(s session.Session, receipt bool) (work.Delivery, bool) {
	var none work.Delivery
	if !strings.HasPrefix(s.Branch, "lola-work/") || d.workStore == nil || d.workReadOnly ||
		s.Source != "native" || s.Kind != session.KindManual || !s.HasAgent() || !s.WithoutLinear ||
		s.Stack || s.Lane != "" || s.GoalManaged() || s.ID != runtime.ManualSessionID(s.Project, s.Branch) {
		return none, false
	}
	d.mu.Lock()
	p := d.cfg.ProjectByName(s.Project)
	if d.cfgErr != "" || p == nil || p.Repo != s.Repo || !repoSlugRe.MatchString(s.Repo) {
		d.mu.Unlock()
		return none, false
	}
	project := workProject(d.cfg, *p)
	d.mu.Unlock()
	x := d.workStore.View()
	lookup := x.DeliveryFor
	if receipt {
		lookup = x.DeliveryReceiptFor
	}
	grant, ok := lookup(s.ID, project)
	if !ok || !validWorkDeliveryScope(grant) || !workSHA.MatchString(grant.Project.Commit) {
		return none, false
	}
	for _, a := range slices.Backward(x.Attempts) {
		if a.Session != s.ID {
			continue
		}
		if a.Ticket == grant.Ticket && a.Project == s.Project && a.Branch == s.Branch &&
			a.Base == grant.Project.Commit && a.Agent == grant.Project.Agent && a.Result == "Worker started" {
			return grant, true
		}
		break
	}
	return none, false
}

// A ticket rule authorizes exact paths. An advisory authorizes its own
// manifests and their companion files. Never mix the two permissions.
func validWorkDeliveryScope(grant work.Delivery) bool {
	if !work.Publishes(grant.Mode) {
		return false
	}
	if grant.Rule == "" {
		return len(grant.Files) == 0 && len(grant.Alerts) > 0 && len(grant.Manifests) > 0
	}
	if strings.TrimSpace(grant.Rule) == "" || grant.Report != "" || len(grant.Alerts) != 0 || len(grant.Manifests) != 0 {
		return false
	}
	return grant.Mode == "pr" && len(grant.Files) == 0 || grant.Mode == "merge" && work.ValidRuleFiles(grant.Files)
}

func workPRMatches(s session.Session, grant work.Delivery) bool {
	pr := s.PR
	base := grant.Project.Base
	if base == "" {
		base = config.DefaultBranchName
	}
	return pr != nil && pr.Number > 0 && s.PRFetchFailures == 0 && pr.RepositoryHead == s.Branch &&
		pr.BaseRef == base && workSHA.MatchString(pr.HeadSHA) && workSHA.MatchString(pr.BaseSHA)
}

func (d *Daemon) workDeliveryNotice(s session.Session, grant work.Delivery, reason string) {
	head := ""
	if s.PR != nil && s.PR.Number > 0 {
		head = s.PR.HeadSHA
		reason = fmt.Sprintf("PR #%d · %s", s.PR.Number, reason)
	}
	if d.workStore.View().HasDeliveryNotice(grant, s.ID, head, reason) {
		return
	}
	err := d.workStore.Update(func(x *work.Image) error {
		return x.DeliveryNotice(grant, s.ID, head, reason, time.Now())
	})
	if err != nil && !errors.Is(err, work.Unchanged) {
		d.logf(s.Project, "Work delivery status: %v", err)
	}
}

// The observer records the receipt before react can tear down the session.
// A stale lookup or failed save keeps the session available for reconciliation.
func (d *Daemon) recordWorkMerge(s session.Session) bool {
	if s.Delivery != state.DeliveryMerged {
		return true
	}
	grant, ok := d.workGrant(s, true)
	if !ok {
		// In read-only mode or while project configuration is stale, keep
		// an active delivery available for the next observation.
		return !d.workDeliveryUnavailable(s)
	}
	if !workPRMatches(s, grant) || s.PR.State != "MERGED" || s.PR.MergedAt.IsZero() {
		d.workDeliveryNotice(s, grant, "Waiting for GitHub to confirm the merged revision.")
		return false
	}
	if err := d.workStore.Update(func(x *work.Image) error {
		return x.ConfirmDelivery(grant, s.ID, s.PR.Number, s.PR.HeadSHA, time.Now())
	}); err != nil {
		d.workDeliveryNotice(s, grant, "Check the merged revision in GitHub before closing this ticket.")
		d.logf(s.Project, "Work merge receipt for %s: %v", s.ID, err)
		return false
	}
	return true
}

// Never silently lose a delivery when a repository disappears or changes
// identity. This lookup can only explain a hold and retain the checkout.
func (d *Daemon) workDeliveryUnavailable(s session.Session) bool {
	if d.workStore == nil || !strings.HasPrefix(s.Branch, "lola-work/") {
		return false
	}
	x := d.workStore.View()
	stored, pending := x.AwaitingDelivery(s.ID)
	if pending && !d.workReadOnly {
		if _, active := x.DeliveryFor(s.ID, stored.Project); active {
			d.workDeliveryNotice(s, stored, "Automatic delivery paused. Check the project and worker permissions.")
		}
	}
	return pending
}

// A local automation may opt into delivery independently of the global
// queue, but an enforced team policy still takes precedence.
func (d *Daemon) workMergeDisabled() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, k := range d.teamPolicy.keys {
		if k.Key == hubproto.KeyMergeQueue && !d.cfg.MergeQueue.Enabled {
			return true
		}
	}
	return false
}

func (d *Daemon) workMergeHold(s session.Session, grant work.Delivery) string {
	pr := s.PR
	switch {
	case !workPRMatches(s, grant):
		return "Check the repository, branch and current GitHub revision."
	case pr.State != "OPEN":
		return "Pull request is closed."
	case pr.IsDraft:
		return "Mark the pull request ready for review."
	case grant.Mode != "merge":
		return "Ready for human review."
	case d.workMergeDisabled():
		return "Team policy disables automatic merging."
	case d.workStore.View().PendingMerge(s.ID) != "":
		return "Merge requested. Check GitHub for confirmation."
	case !pr.ReviewKnown || pr.ReviewDecision != "" && pr.ReviewDecision != "APPROVED":
		return "Waiting for GitHub review approval."
	case len(pr.SuccessfulCI) == 0 || pr.ChecksState != "pass":
		return "Waiting for a successful CI job and passing required checks."
	case pr.Mergeable != "MERGEABLE":
		return "GitHub has not confirmed mergeability."
	case s.AgentState != state.AgentIdle || s.QueueHeld || time.Now().Before(s.StopHoldUntil) || s.PendingFeedback != "" || s.PendingBroadcast != "":
		return "Waiting for the worker and queued feedback."
	case !d.reviewGatesOpen(s):
		return "Waiting for required Lola reviews."
	}
	return ""
}

// A held Work PR must not block other ready pull requests in the repository.
func (d *Daemon) workQueueMember(s session.Session) bool {
	if s.PR == nil || s.PR.State == "MERGED" {
		return false
	}
	grant, ok := d.workDelivery(s)
	if !ok {
		d.workDeliveryUnavailable(s)
		return false
	}
	if reason := d.workMergeHold(s, grant); reason != "" {
		d.workDeliveryNotice(s, grant, reason)
		return false
	}
	return true
}

// Every alert's exact manifest must change. Only a companion manifest
// or lockfile from the same package and directory may change alongside it.
func dependencyFilesOnly(files, manifests []string) bool {
	if len(manifests) == 0 {
		return false
	}
	allowed := map[string]bool{}
	for _, file := range manifests {
		if path.Clean(file) != file || strings.HasPrefix(file, ".") || strings.HasPrefix(file, "/") ||
			strings.Contains(file, "/.") || strings.ContainsAny(file, "\\\n\r") || !slices.Contains(files, file) {
			return false
		}
		dir, name := path.Split(file)
		for _, group := range [][]string{
			{"package.json", "package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock"},
			{"go.mod", "go.sum"}, {"Cargo.toml", "Cargo.lock"}, {"composer.json", "composer.lock"},
			{"pyproject.toml", "poetry.lock", "uv.lock"}, {"Pipfile", "Pipfile.lock"}, {"pubspec.yaml", "pubspec.lock"},
			{"requirements.txt"}, {"Gemfile.lock"}, {"Package.resolved"}, {"Podfile.lock"}, {"pom.xml"},
			{"gradle.lockfile"}, {"libs.versions.toml"}, {"packages.lock.json"}, {"Directory.Packages.props"}, {"mix.lock"},
		} {
			if slices.Contains(group, name) {
				for _, companion := range group {
					// A lockfile may be accompanied by its manifest but
					// never by a different package manager's lockfile.
					if companion == name || name == group[0] || companion == group[0] {
						allowed[dir+companion] = true
					}
				}
			}
		}
	}
	for _, file := range files {
		if !allowed[file] {
			return false
		}
	}
	return len(files) > 0
}

func (d *Daemon) advanceWorkHead(ctx context.Context, e queueEntry, method string) string {
	s, pr := e.s, e.s.PR
	grant, ok := d.workDelivery(s)
	if !ok || e.repo != s.Repo {
		return mqBlocked
	}
	hold := func(reason string) string {
		d.workDeliveryNotice(s, grant, reason)
		return mqBlocked
	}
	if reason := d.workMergeHold(s, grant); reason != "" {
		return hold(reason)
	}
	if d.prReadiness == nil || d.verifyReviewHead == nil || d.prModifiedFiles == nil || s.Worktree == "" ||
		d.prForBranch == nil || d.requiredChecks == nil || d.behindBy == nil || d.mergePR == nil {
		return hold("Cannot verify the pull request and local checkout.")
	}
	read, cancel := context.WithTimeout(ctx, observeExecTimeout)
	defer cancel()
	if err := d.verifyReviewHead(read, s.Worktree, pr.HeadSHA); err != nil {
		return hold("The worker checkout must be clean and match the pull request.")
	}
	files, err := d.prModifiedFiles(read, e.repo, pr.Number, pr.BaseSHA, pr.HeadSHA)
	if err != nil {
		return hold("Cannot verify the GitHub diff. Only edits to existing files can merge automatically.")
	}
	if grant.Rule != "" {
		if !work.ValidRuleFiles(files) || slices.ContainsFunc(files, func(file string) bool { return !slices.Contains(grant.Files, file) }) {
			return hold("Review the GitHub diff. Every changed file must be listed in the ticket rule.")
		}
	} else if !dependencyFilesOnly(files, grant.Manifests) {
		return hold("Review the GitHub diff. Only changes to the affected manifests and their lockfiles can merge automatically.")
	}
	if behind, err := d.behindBy(read, e.repo, e.base, pr.HeadSHA); err != nil || behind != 0 {
		return hold("Update the pull request to the latest default branch and rerun CI.")
	}
	ready, err := d.prReadiness(read, e.repo, pr.Number)
	if err != nil || ready.Number != pr.Number || ready.Head != pr.HeadSHA || ready.Base != pr.BaseSHA ||
		ready.BaseRef != e.base || ready.ChecksHead != pr.HeadSHA || ready.Checks != "pass" {
		return hold("Waiting for GitHub to confirm passing checks on the current revision.")
	}
	if reason := d.manualMergeBlocked(s, ready); reason != "" {
		return hold(reason)
	}
	if !d.profileContractsCurrent(read, s) {
		return hold("Review requirements changed. Check the latest review.")
	}
	fresh, err := d.prForBranch(read, e.repo, s.Branch)
	if err != nil || fresh == nil || fresh.Number != pr.Number || fresh.HeadSHA != pr.HeadSHA || fresh.BaseSHA != pr.BaseSHA {
		return hold("Pull request changed. Waiting for fresh checks.")
	}
	// At an unattended merge boundary a failed ruleset lookup is distinct
	// from a branch that has no required checks. Bypass the observer's cache.
	required, err := d.requiredChecks(read, e.repo, e.base)
	if err != nil {
		return hold("Cannot verify required GitHub checks on the target branch.")
	}
	fresh.ApplyRequired(required)
	// GitHub's general rollup treats skipped jobs as passing. A successful
	// lint job cannot substitute for a skipped required test job.
	for _, name := range required {
		if !scm.IsLolaContext(name) && !slices.Contains(fresh.SuccessfulCI, name) {
			return hold("Waiting for all required CI jobs to complete successfully.")
		}
	}
	s.PR = fresh
	if reason := d.workMergeHold(s, grant); reason != "" {
		return hold(reason)
	}
	if err := d.verifyReviewHead(read, s.Worktree, fresh.HeadSHA); err != nil || read.Err() != nil {
		return hold("The worker checkout changed during verification.")
	}

	// Serialize the final recheck and bounded write with human cancellation,
	// manager changes and goal ownership. Never run gh in a store transaction.
	d.workDeliveryMu.Lock()
	defer d.workDeliveryMu.Unlock()
	d.goalMu.Lock()
	defer d.goalMu.Unlock()
	cur, ok := d.sessions.Get(s.ID)
	if !ok || cur.PR == nil || cur.PR.Number != fresh.Number || cur.PR.HeadSHA != fresh.HeadSHA ||
		cur.PR.BaseSHA != fresh.BaseSHA || cur.Worktree != s.Worktree || cur.Branch != s.Branch || cur.Repo != s.Repo ||
		d.goalHold(cur.IssueUUID, "") != "" || stopping(ctx) {
		return mqBlocked
	}
	if live, ok := d.workDelivery(cur); !ok || !live.SameGrant(grant) || d.workMergeHold(cur, live) != "" {
		return mqBlocked
	}
	d.mu.Lock()
	methodCurrent := d.cfg.MergeQueueMethod() == method
	d.mu.Unlock()
	if !methodCurrent || read.Err() != nil {
		return mqBlocked
	}
	if err := d.workStore.Update(func(x *work.Image) error {
		return x.ReserveMerge(grant, s.ID, fresh.Number, fresh.HeadSHA, time.Now())
	}); err != nil {
		return mqBlocked
	}
	write, release := context.WithTimeout(ctx, observeExecTimeout)
	defer release()
	if err := d.mergePR(write, e.repo, fresh.Number, method, fresh.HeadSHA); err != nil {
		d.workDeliveryNotice(s, grant, "Merge unconfirmed. Check GitHub before retrying manually.")
		return mqFailed
	}
	return mqMerging
}
