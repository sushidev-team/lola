package scm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var alertRepo = regexp.MustCompile(`^[a-zA-Z0-9_-]+/[a-zA-Z0-9_.-]+$`)

// Dependabot returns a bounded summary of existing alerts. Never forward raw
// advisory prose, URLs, response bodies or gh diagnostics to the provider.
func (c *Client) Dependabot(ctx context.Context, repo string) string {
	const unknown = "Dependabot unavailable. Check repository and alert read access."
	if !alertRepo.MatchString(repo) || strings.HasSuffix(repo, "/.") || strings.HasSuffix(repo, "/..") {
		return unknown
	}
	out, _, err := c.run(ctx, "api", "repos/"+repo+"/dependabot/alerts?state=open&per_page=11&sort=created&direction=desc")
	var rows []struct {
		Number     int
		Dependency struct{ Package struct{ Name string } }
		Advisory   struct {
			CVE      string `json:"cve_id"`
			GHSA     string `json:"ghsa_id"`
			Severity string
		} `json:"security_advisory"`
	}
	if err != nil || json.Unmarshal(out, &rows) != nil || rows == nil {
		return unknown
	}
	if len(rows) == 0 {
		return "No open Dependabot alerts returned."
	}
	var lines []string
	for _, r := range rows[:min(len(rows), 10)] {
		a := r.Advisory
		if r.Number <= 0 || a.GHSA == "" || r.Dependency.Package.Name == "" {
			return unknown
		}
		lines = append(lines, fmt.Sprintf("#%d %.16s %.32s %.32s %.96s", r.Number, a.Severity, a.GHSA, a.CVE, r.Dependency.Package.Name))
	}
	if len(rows) > 10 {
		lines = append(lines, "Partial results: newest 10 open alerts only.")
	}
	return strings.Join(lines, "\n")
}
