package projectgit

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// SourceQuery is a literal search or a window around a line. The caller
// supplies the trusted worktree separately. Neither query can open a path.
type SourceQuery struct {
	Search []string `json:"search,omitempty"`
	File   string   `json:"file,omitempty"`
	Line   int      `json:"line,omitempty"`
}

func sourceName(name string) bool {
	if strings.Contains(name, ".min.") || privateCue.MatchString(name) {
		return false
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".svelte", ".vue", ".astro", ".jsx", ".tsx", ".js", ".ts", ".mjs", ".html", ".css", ".scss",
		".php", ".twig", ".erb", ".rb", ".py", ".go", ".rs", ".cs", ".java", ".kt", ".swift", ".ex", ".heex":
		return true
	case ".json":
		// Localized UI strings often lead to the component via their key.
		for _, part := range strings.Split(path.Dir(name), "/") {
			switch part {
			case "lang", "locales", "translations", "i18n":
				return true
			}
		}
	}
	return false
}

// Sources searches live files, including uncommitted edits. Even for a
// sandboxed session this runs no Git, shell, hooks or project code. WalkDir
// skips symlinks and os.Root confines opens if a directory changes mid-walk.
func (q SourceQuery) Sources(ctx context.Context, dir string) []string {
	if !filepath.IsAbs(dir) || len(q.Search) > 6 || len(q.File) > 500 {
		return nil
	}
	var terms []string
	for _, s := range q.Search {
		s = strings.ToLower(strings.TrimSpace(s))
		if len(s) >= 3 && len(s) <= 120 && !strings.ContainsAny(s, "\r\n") {
			terms = append(terms, s)
		}
	}
	if len(terms) == 0 && (q.File == "" || len(q.Search) != 0) {
		return nil
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	if actual, err := root.Stat("."); err != nil || !os.SameFile(info, actual) {
		return nil
	}
	// A temporary shell's working directory might be an arbitrary folder.
	if git, err := root.Lstat(".git"); err != nil || !(git.IsDir() || git.Mode().IsRegular()) {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	type hit struct {
		score int
		text  string
	}
	var hits []hit
	entries, remaining := 40000, 48<<20
	_ = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		entries--
		if ctx.Err() != nil || entries < 0 || remaining <= 0 {
			return fs.SkipAll
		}
		if err != nil || name == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || len(name) > 500 || strings.ContainsAny(name, "\n\r") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "node_modules", "vendor", "dist", "build", "target", "coverage", "storage", "cache", "venv", "Pods":
				return fs.SkipDir
			}
			if _, err := root.Lstat(name + "/.git"); !os.IsNotExist(err) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !sourceName(name) || (q.File != "" && q.File != name) {
			return nil
		}
		data, ok := readSourceFile(root, name)
		if !ok || bytes.Contains(data, []byte("PRIVATE KEY-----")) {
			return nil
		}
		remaining -= len(data)
		score, line := sourceMatch(name, data, terms, q.Line)
		if score == 0 || (len(hits) == 8 && hits[7].score >= score) {
			return nil
		}
		text := sourceWindow(name, data, line)
		if text == "" {
			return nil
		}
		hits = append(hits, hit{score, text})
		if q.File != "" {
			return fs.SkipAll
		}
		slices.SortStableFunc(hits, func(a, b hit) int { return b.score - a.score })
		hits = hits[:min(8, len(hits))]
		return nil
	})
	var out []string
	for _, h := range hits {
		out = append(out, h.text)
	}
	return out
}

func sourceMatch(name string, data []byte, terms []string, line int) (int, int) {
	if len(terms) == 0 {
		return 1, max(1, line)
	}
	body, filename := strings.ToLower(string(data)), strings.ToLower(name)
	score, first := 0, 0
	for _, term := range terms {
		if strings.Contains(filename, term) {
			score += 2
		}
		if at := strings.Index(body, term); at >= 0 {
			score++
			if first == 0 {
				first = 1 + strings.Count(body[:at], "\n")
			}
		}
	}
	return score, max(1, first)
}

// Keep the matching line in view even after unusually long preceding lines.
// Preserve original line numbers when filtering sensitive or generated lines.
func sourceWindow(name string, data []byte, line int) string {
	lines := strings.Split(string(data), "\n")
	if line > len(lines) {
		return ""
	}
	start, size := line, 0
	for start > 1 && start > line-12 && size < 1200 {
		start--
		size += len(lines[start-1])
	}
	var b strings.Builder
	for i := start; i <= min(len(lines), line+16) && b.Len() < 3500; i++ {
		if s := lines[i-1]; strings.TrimSpace(s) != "" && PortContextSafe(s) {
			fmt.Fprintf(&b, "%d %s\n", i, s)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return name + "\n" + b.String()
}
