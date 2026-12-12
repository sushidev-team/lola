package projectgit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSourceQueryReadsOnlyLocalSource(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	query := SourceQuery{Search: []string{"expiry"}}
	write("src/Pool.vue", "const expiry = true\nconst password = 'hidden'\n<section v-if=\"expiry\">")
	if got := query.Sources(t.Context(), dir); len(got) > 0 {
		t.Fatal("searched a non-repository")
	}
	for _, name := range []string{
		".git/other.ts", ".lola/context/file.vue", "vendor/Pool.vue", "node_modules/Pool.vue",
		".env", "config.json", "credentials.ts", "nested/.git", "nested/src/app.ts",
	} {
		write(name, "expiry hidden")
	}
	write("binary.ts", "expiry\x00hidden")
	write("large.ts", "expiry"+strings.Repeat("x", 128<<10))
	write("key.ts", "expiry -----BEGIN PRIVATE KEY-----")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "external.ts"), []byte("expiry hidden"), 0600); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"link.ts": filepath.Join(outside, "external.ts"), "link": outside, "alias.ts": ".git/other.ts"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	got := query.Sources(t.Context(), dir)
	if len(got) != 1 || !strings.Contains(got[0], "src/Pool.vue\n1 const expiry") || !strings.Contains(got[0], "3 <section") || strings.Contains(got[0], "hidden") {
		t.Fatalf("unexpected excerpts: %q", got)
	}
	for _, file := range []string{"../external.ts", filepath.Join(outside, "external.ts"), "link.ts", "alias.ts", "link/external.ts", ".git/other.ts", "credentials.ts"} {
		if got := (SourceQuery{File: file, Line: 1}).Sources(t.Context(), dir); len(got) > 0 {
			t.Errorf("looked up %q: %v", file, got)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if len(query.Sources(ctx, dir)) != 0 {
		t.Fatal("searched after cancellation")
	}
}

func TestSourceQueryRanksAndNarrowsResults(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"a.ts", "b.ts", "c.ts", "d.ts", "e.ts", "f.ts", "g.ts", "h.ts", "pool.ts"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte("Expiry\n"+strings.Repeat("// unrelated\n", 48)+"showDetails()"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	got := (SourceQuery{Search: []string{"expiry", "pool"}}).Sources(t.Context(), dir)
	if len(got) != 8 || !strings.HasPrefix(got[0], "pool.ts\n1 Expiry") || strings.Contains(got[0], "showDetails") {
		t.Fatalf("bad matches: %q", got)
	}
	got = (SourceQuery{File: "pool.ts", Line: 50}).Sources(t.Context(), dir)
	if len(got) != 1 || !strings.Contains(got[0], "50 showDetails()") || strings.Contains(got[0], "Expiry") {
		t.Fatalf("bad line window: %q", got)
	}
}
