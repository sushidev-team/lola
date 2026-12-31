package scm

import (
	"slices"
	"strings"
	"testing"
)

func TestPRModifiedFiles(t *testing.T) {
	base := strings.Repeat("a", 40)
	body := `{"data":{"repository":{"pullRequest":{"number":42,"state":"OPEN","baseRefOid":"` + base + `","headRefOid":"` + testSHA + `","changedFiles":2,"files":{"totalCount":2,"pageInfo":{"hasNextPage":false},"nodes":[{"path":"go.mod","changeType":"MODIFIED"},{"path":"go.sum","changeType":"MODIFIED"}]}}}}}`
	read := func(body string) ([]string, error) {
		bin, _ := fakeGh(t, body, 0)
		return (&Client{GhBin: bin}).PRModifiedFiles(t.Context(), "acme/nori", 42, base, testSHA)
	}
	if got, err := read(body); err != nil || !slices.Equal(got, []string{"go.mod", "go.sum"}) {
		t.Fatal(got, err)
	}
	for _, change := range [][2]string{
		{testSHA, base}, {base, testSHA}, {"OPEN", "CLOSED"}, {"42,", "41,"},
		{`"data"`, `"errors":[{}],"data"`}, {`"changedFiles":2`, `"changedFiles":3`},
		{`"totalCount":2`, `"totalCount":3`}, {"false", "true"}, {"false", "null"},
		{"MODIFIED", "DELETED"}, {"MODIFIED", "RENAMED"}, {"MODIFIED", "ADDED"},
		{"MODIFIED", ""}, {"go.sum", "go.mod"}, {"go.sum", ""},
	} {
		if got, err := read(strings.Replace(body, change[0], change[1], 1)); err == nil || got != nil {
			t.Errorf("accepted invalid file response %q: %v", change, got)
		}
	}
}
