package work

import (
	"slices"
	"strings"
	"time"

	"github.com/sushidev-team/lola/internal/research"
)

// The web agent sees the chosen automation prompt, never standing instructions,
// conversations, project IDs, ticket text, file contents or alert data. Only reuse public product names.
func (x *Image) ResearchRequest(q Turn, now time.Time) research.Request {
	r := research.Request{Prompt: q.Text, Date: now.Format(time.DateOnly)}
	seen := map[string]bool{}
	for _, e := range slices.Backward(x.Events) {
		if e.Manager != q.Manager {
			continue
		}
		if e.Kind == "status" && e.Text == "Manager settings saved" {
			break
		}
		if e.Kind != "reply" || e.ReportID == 0 || e.ReportName != q.Report {
			continue
		}
		for _, f := range e.Findings {
			key := strings.ToLower(f.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			r.PreviouslySeen = append(r.PreviouslySeen, f.Name)
			if len(r.PreviouslySeen) >= 36 {
				return r
			}
		}
	}
	return r
}

func (x *Image) reply(q Turn, c Context, text string) {
	x.Add(c.Now, q.Manager, q.Ticket, "reply", text, "")
	if q.Op == "run" {
		e := &x.Events[len(x.Events)-1]
		e.ReportID = q.EventID
		e.ReportName = q.Report
		e.ReportOnly = q.Output == ""
		e.Findings = c.Findings
	}
}
