package scm

import (
	"strings"
	"testing"
)

func TestDependabot(t *testing.T) {
	for _, test := range []struct{ body, want string }{
		{`[{"number":7,"dependency":{"package":{"name":"lib"}},"security_advisory":{"ghsa_id":"GHSA-example","severity":"high","summary":"private prose"}}]`, "#7 high GHSA-example"},
		{"[]", "No open"}, {"null", "unavailable"}, {"{}", "unavailable"},
	} {
		bin, _ := fakeGhRouter(t, map[string]ghResp{"api": {out: test.body}})
		got := (&Client{GhBin: bin}).Dependabot(t.Context(), "owner/repo")
		if !strings.Contains(got, test.want) || strings.Contains(got, "private prose") {
			t.Fatal(got)
		}
	}
}
