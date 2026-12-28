package gitrepo

import (
	"context"
	"errors"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Excerpt reads one explicitly requested regular blob. No checkout, filters,
// symlink traversal, revision expressions or repository-supplied commands.
func (r CodeReader) Excerpt(ctx context.Context, dir, commit, file string) (string, error) {
	bad := errors.New("choose a committed text file up to 64 KiB")
	if dir == "" || !objectID.MatchString(commit) || path.Clean(file) != file || path.IsAbs(file) || file == "." || file == ".." || strings.HasPrefix(file, "../") || strings.ContainsAny(file, "\\\x00\r\n\t") {
		return "", bad
	}
	run := r.Run
	if run == nil {
		run = readCodeGit
	}
	entry, err := run(ctx, dir, "ls-tree", "-l", "-z", commit, "--", file)
	meta, name, ok := strings.Cut(string(entry), "\t")
	fields := strings.Fields(meta)
	if err != nil || !ok || name != file+"\x00" || len(fields) != 4 || (fields[0] != "100644" && fields[0] != "100755") || fields[1] != "blob" || !objectID.MatchString(fields[2]) {
		return "", bad
	}
	size, err := strconv.Atoi(fields[3])
	if err != nil || size < 0 || size > 65536 {
		return "", bad
	}
	b, err := run(ctx, dir, "cat-file", "blob", fields[2])
	if err != nil || len(b) != size || !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return "", bad
	}
	if len(b) > 8000 {
		return string(b[:8000]) + "\n[truncated]", nil
	}
	return string(b), nil
}

// Listing returns only the named directory's immediate children. A literal
// trailing slash asks ls-tree for the entries, not the tree object itself.
func (r CodeReader) Listing(ctx context.Context, dir, commit, folder string) (string, error) {
	bad := errors.New("choose a committed directory ending in / or . for the root")
	args := []string{"ls-tree", "-z", "--name-only", commit}
	if dir == "" || !objectID.MatchString(commit) {
		return "", bad
	}
	if folder != "." {
		d, ok := strings.CutSuffix(folder, "/")
		if !ok || d == "" || d == "." || d == ".." || strings.HasPrefix(d, "../") || path.IsAbs(d) || path.Clean(d) != d || strings.ContainsAny(d, "\\\x00\r\n\t") {
			return "", bad
		}
		args = append(args, "--", folder)
	}
	run := r.Run
	if run == nil {
		run = readCodeGit
	}
	b, err := run(ctx, dir, args...)
	if err != nil || len(b) == 0 {
		return "", bad
	}
	var out strings.Builder
	for _, name := range strings.Split(string(b), "\x00") {
		if name == "" {
			continue
		}
		if out.Len()+len(name) > 4000 {
			out.WriteString("[truncated]")
			break
		}
		out.WriteString(strconv.Quote(name))
		out.WriteByte('\n')
	}
	return out.String(), nil
}
