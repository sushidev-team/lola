package scm

import (
	"fmt"
	"strings"
	"testing"
)

const highAlert = `{"number":7,"state":"open","dependency":{"package":{"name":"lib"},"manifest_path":"web/package-lock.json"},"security_advisory":{"ghsa_id":"GHSA-example","cve_id":"CVE-2025-1234","severity":"high","summary":"private prose"},"security_vulnerability":{"first_patched_version":{"identifier":"1.2.3"}}}`

func TestDependabot(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		code int
		want string
	}{
		{"open", "[" + highAlert + "]", 0, "#7 high GHSA-example CVE-2025-1234 lib in web/package-lock.json first patch 1.2.3"},
		{"empty", "[]", 0, "No open"},
		{"missing page", "", 0, alertUnknown},
		{"null", "null", 0, alertUnknown},
		{"object", "{}", 0, alertUnknown},
		{"truncated", "[" + highAlert + "]\n[", 0, alertUnknown},
		{"invalid later page", "[" + highAlert + "]\nnull", 0, alertUnknown},
		{"duplicate", "[" + highAlert + "]\n[" + highAlert + "]", 0, alertUnknown},
		{"closed", `[{"number":1,"state":"dismissed"}]`, 0, alertUnknown},
		{"no state", `[{"number":1}]`, 0, alertUnknown},
		{"no number", `[{"state":"open"}]`, 0, alertUnknown},
		{"failed last page", "[" + highAlert + "]", 1, alertUnknown},
		{"too many pages", strings.Repeat("[]", alertReadPages+1), 0, alertLimit},
		{"oversize", "[" + highAlert + "]" + strings.Repeat(" ", alertReadBytes), 0, alertLimit},
	} {
		t.Run(test.name, func(t *testing.T) {
			bin, _ := fakeGhRouter(t, map[string]ghResp{"api": {out: test.body, code: test.code, err: "private diagnostic"}})
			got := (&Client{GhBin: bin}).Dependabot(t.Context(), "owner/repo")
			if !strings.Contains(got, test.want) || strings.Contains(got, "private") {
				t.Fatal(got)
			}
			if (test.want == alertUnknown || test.want == alertLimit) && strings.Contains(got, "#7") {
				t.Fatalf("partial results leaked: %s", got)
			}
		})
	}
}

func TestDependabotCountsAllPagesBeforeLimitingDetails(t *testing.T) {
	var first []string
	for i := 110; i > 10; i-- {
		first = append(first, fmt.Sprintf(`{"number":%d,"state":"open","dependency":{"package":{"name":"pkg-%d","ecosystem":"npm"},"manifest_path":"frontend/package-lock.json"},"security_advisory":{"severity":"low"}}`, i, i))
	}
	last := `[{"number":2,"state":"open","security_advisory":{"severity":"low"},"security_vulnerability":{"severity":"critical"}},{"number":3,"state":"open","security_advisory":{"severity":"medium"}},` + highAlert + "]"
	bin, log := fakeGhRouter(t, map[string]ghResp{"api": {out: "[" + strings.Join(first, ",") + "]\n" + last}})
	got := (&Client{GhBin: bin}).Dependabot(t.Context(), "owner/repo")
	if args := readFile(t, log); strings.TrimSpace(args) != "api repos/owner/repo/dependabot/alerts?state=open&per_page=100 --paginate" {
		t.Fatalf("expected one paginated read, got %q", args)
	}
	for _, s := range []string{"103 open Dependabot alerts across all pages", "1 critical, 1 high, 1 moderate, 100 low, 0 unknown severity", "1 with a known first patch", "Details shown for", "of 103 alerts", "#2 critical", "#7 high", "#3 moderate"} {
		if !strings.Contains(got, s) {
			t.Fatalf("missing %q in %s", s, got)
		}
	}
	if len(got) > alertReportBytes || strings.Index(got, "#2 critical") > strings.Index(got, "#7 high") || strings.Index(got, "#7 high") > strings.Index(got, "#3 moderate") || strings.Index(got, "#3 moderate") > strings.Index(got, "#110 low") {
		t.Fatalf("expected bounded details, highest severity first: %s", got)
	}
}

func TestDependabotBoundsAndFiltersMetadata(t *testing.T) {
	body := `[{"number":8,"state":"open","dependency":{"package":{"name":"private\nprose"},"manifest_path":"../private"},"security_advisory":{"ghsa_id":"GHSA-example\nprivate","severity":"private","cve_id":"https://private"},"security_vulnerability":{"first_patched_version":{"identifier":"private prose"}}}]`
	bin, _ := fakeGhRouter(t, map[string]ghResp{"api": {out: body}})
	got := (&Client{GhBin: bin}).Dependabot(t.Context(), "owner/repo")
	if strings.Contains(got, "private") || !strings.Contains(got, "1 unknown severity") || !strings.Contains(got, "#8 unknown package unknown patch unknown") {
		t.Fatal(got)
	}
}

func TestDependabotAlertLimit(t *testing.T) {
	var body strings.Builder
	body.WriteString("[")
	for i := 1; i <= alertReadRows+1; i++ {
		if i > 1 {
			body.WriteByte(',')
		}
		fmt.Fprintf(&body, `{"number":%d,"state":"open"}`, i)
	}
	body.WriteByte(']')
	bin, _ := fakeGhRouter(t, map[string]ghResp{"api": {out: body.String()}})
	if got := (&Client{GhBin: bin}).Dependabot(t.Context(), "owner/repo"); got != alertLimit {
		t.Fatalf("want limit warning, got %s", got)
	}
}

func TestDependabotDistinctPackagesWithinSeverity(t *testing.T) {
	duplicate := strings.Replace(highAlert, `"number":7`, `"number":6`, 1)
	other := strings.Replace(strings.Replace(highAlert, `"number":7`, `"number":5`, 1), `"lib"`, `"other"`, 1)
	bin, _ := fakeGhRouter(t, map[string]ghResp{"api": {out: "[" + strings.Join([]string{highAlert, duplicate, other}, ",") + "]"}})
	got := (&Client{GhBin: bin}).Dependabot(t.Context(), "owner/repo")
	if !strings.Contains(got, "3 high") || strings.Index(got, "#5 high") < 0 || strings.Index(got, "#5 high") > strings.Index(got, "#6 high") {
		t.Fatal(got)
	}
}
