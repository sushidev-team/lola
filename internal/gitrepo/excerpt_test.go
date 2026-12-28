package gitrepo

import (
	"context"
	"strings"
	"testing"
)

func TestExcerpt(t *testing.T) {
	sha := strings.Repeat("a", 40)
	mode := "100644"
	calls := 0
	r := CodeReader{Run: func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		calls++
		if args[0] == "ls-tree" {
			return []byte(mode + " blob " + sha + " 4\tREADME.md\x00"), nil
		}
		if strings.Join(args, " ") != "cat-file blob "+sha {
			t.Fatal(args)
		}
		return []byte("text"), nil
	}}
	for _, file := range []string{"../secret", "/secret", "dir/../x", "a\nb"} {
		if _, err := r.Excerpt(t.Context(), "repo", sha, file); err == nil || calls != 0 {
			t.Fatal(file)
		}
	}
	if got, err := r.Excerpt(t.Context(), "repo", sha, "README.md"); err != nil || got != "text" {
		t.Fatal(got, err)
	}
	mode = "120000"
	if _, err := r.Excerpt(t.Context(), "repo", sha, "README.md"); err == nil || calls != 3 {
		t.Fatal("followed symlink")
	}
}
