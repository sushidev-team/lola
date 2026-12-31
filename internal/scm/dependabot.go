package scm

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	alertReadBytes   = 8 << 20
	alertReadPages   = 100
	alertReadRows    = 5000
	alertReportBytes = 4096
	alertUnknown     = "Dependabot unavailable. Open alert count unknown. Check repository access or retry the incomplete read."
	alertLimit       = "Dependabot response exceeded the report limit. Open alert count unknown."
)

var (
	alertRepo       = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+$`)
	alertPackage    = regexp.MustCompile(`^[a-zA-Z0-9@][a-zA-Z0-9@/._+:-]{0,213}$`)
	alertID         = regexp.MustCompile(`^(GHSA-[a-zA-Z0-9-]+|CVE-[0-9]{4}-[0-9]+)$`)
	alertPath       = regexp.MustCompile(`^[a-zA-Z0-9@._+-][a-zA-Z0-9@./_+-]{0,255}$`)
	alertSeverities = [...]string{"critical", "high", "moderate", "low", "unknown"}
	alertVersion    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.+_-]{0,63}$`)
)

type dependabotAlert struct {
	Number     int
	State      string
	Dependency struct {
		Manifest string `json:"manifest_path"`
		Package  struct{ Name, Ecosystem string }
	}
	Advisory struct {
		CVE      string `json:"cve_id"`
		GHSA     string `json:"ghsa_id"`
		Severity string
	} `json:"security_advisory"`
	Vulnerability struct {
		Severity string
		Patched  struct{ Identifier string } `json:"first_patched_version"`
	} `json:"security_vulnerability"`
}

// Dependabot reports counts only after every page and the gh exit status
// check out. Stream the unabridged response separately from the small amount
// of metadata the provider gets. Never forward diagnostics or advisory prose.
func (c *Client) Dependabot(ctx context.Context, repo string) string {
	if !alertRepo.MatchString(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") {
		return alertUnknown
	}
	bin, err := c.resolveBin()
	if err != nil {
		return alertUnknown
	}
	ctx, cancel := context.WithTimeout(ctx, reactionExecTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "api", "repos/"+repo+"/dependabot/alerts?state=open&per_page=100", "--paginate")
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return alertUnknown
	}
	stop := context.AfterFunc(ctx, func() { out.Close() })
	defer stop()
	input := &io.LimitedReader{R: out, N: alertReadBytes + 1}
	details, problem := readDependabot(input)
	if input.N == 0 {
		problem = alertLimit
	}
	if problem != "" {
		cancel() // Parsing stopped before EOF. Do not leave gh blocked on a full pipe.
	}
	err = cmd.Wait()
	if problem != "" {
		return problem
	}
	if err != nil || ctx.Err() != nil {
		return alertUnknown
	}
	return summarizeAlerts(details)
}

type alertDetail struct {
	rank      int
	pkg, text string
	patched   bool
}

// gh api --paginate can emit consecutive arrays. Decode one alert at a
// time so an untrusted page can't allocate an unbounded slice of structs.
func readDependabot(input io.Reader) ([]alertDetail, string) {
	var details []alertDetail
	seen := map[int]bool{}
	dec := json.NewDecoder(input)
	for page := 0; ; page++ {
		start, err := dec.Token()
		if err == io.EOF && page > 0 {
			return details, ""
		}
		if err != nil || start != json.Delim('[') {
			return nil, alertUnknown
		}
		if page >= alertReadPages {
			return nil, alertLimit
		}
		for dec.More() {
			if len(details) >= alertReadRows {
				return nil, alertLimit
			}
			var row dependabotAlert
			if dec.Decode(&row) != nil || row.Number <= 0 || row.State != "open" || seen[row.Number] {
				return nil, alertUnknown
			}
			seen[row.Number] = true
			details = append(details, row.detail())
		}
		if end, err := dec.Token(); err != nil || end != json.Delim(']') {
			return nil, alertUnknown
		}
	}
}

// A missing patch or unrecognized field does not erase a verified alert.
// Keep only single-line identifiers, versions and relative manifest paths.
func (row dependabotAlert) detail() alertDetail {
	severity := strings.ToLower(cmp.Or(row.Vulnerability.Severity, row.Advisory.Severity))
	if severity == "medium" {
		severity = "moderate"
	}
	rank := slices.Index(alertSeverities[:], severity)
	if rank < 0 {
		rank = len(alertSeverities) - 1
	}
	d := alertDetail{rank: rank}
	d.text = fmt.Sprintf("#%d %s", row.Number, alertSeverities[rank])
	for _, id := range []string{row.Advisory.GHSA, row.Advisory.CVE} {
		if len(id) <= 64 && alertID.MatchString(id) {
			d.text += " " + id
		}
	}
	pkg := row.Dependency.Package
	if alertPackage.MatchString(pkg.Name) && !strings.Contains(pkg.Name, "//") {
		d.pkg = pkg.Name
		if len(pkg.Ecosystem) <= 16 && alertVersion.MatchString(pkg.Ecosystem) {
			d.pkg = pkg.Ecosystem + ":" + d.pkg
		}
		d.text += " " + d.pkg
	} else {
		d.text += " package unknown"
	}
	if file := row.Dependency.Manifest; alertPath.MatchString(file) && path.Clean(file) == file && !strings.HasPrefix(file, "..") {
		d.text += " in " + file
	}
	if version := row.Vulnerability.Patched.Identifier; alertVersion.MatchString(version) {
		d.text += " first patch " + version
		d.patched = true
	} else {
		d.text += " patch unknown"
	}
	return d
}

func summarizeAlerts(details []alertDetail) string {
	if len(details) == 0 {
		return "No open Dependabot alerts returned across all pages."
	}
	// Within each severity show distinct packages before repeated alerts.
	// Preserve GitHub's ordering within each group.
	var counts [len(alertSeverities)]int
	var groups [len(alertSeverities)]struct{ first, rest []string }
	type key struct {
		rank int
		pkg  string
	}
	seen := map[key]bool{}
	patched := 0
	for _, d := range details {
		counts[d.rank]++
		if d.patched {
			patched++
		}
		k := key{d.rank, d.pkg}
		g := &groups[d.rank]
		if d.pkg == "" || seen[k] {
			g.rest = append(g.rest, d.text)
		} else {
			g.first = append(g.first, d.text)
			seen[k] = true
		}
	}
	header := fmt.Sprintf("%d open Dependabot alerts across all pages. %d critical, %d high, %d moderate, %d low, %d unknown severity. %d with a known first patch.",
		len(details), counts[0], counts[1], counts[2], counts[3], counts[4], patched)
	var rows strings.Builder
	shown := 0
	for _, g := range groups {
		for _, line := range append(g.first, g.rest...) {
			// Reserve room for the display limit without cutting an identifier.
			if len(header)+rows.Len()+1+len(line)+80 > alertReportBytes {
				return fmt.Sprintf("%s Details shown for %d of %d alerts, highest severity first.%s", header, shown, len(details), rows.String())
			}
			rows.WriteString("\n" + line)
			shown++
		}
	}
	return header + rows.String()
}
