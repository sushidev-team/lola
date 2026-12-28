package gitrepo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Materialize copies regular committed blobs only. No checkout, filters,
// symlink traversal, Git metadata or inherited working-tree content.
func Materialize(ctx context.Context, repo, commit, dest string) error {
	if !objectID.MatchString(commit) {
		return errors.New("invalid commit")
	}
	list := codeGitCommand(ctx, repo, "--no-replace-objects", "ls-tree", "-rz", commit)
	pipe, err := list.StdoutPipe()
	if err != nil {
		return err
	}
	if err = list.Start(); err != nil {
		return err
	}
	b, err := io.ReadAll(io.LimitReader(pipe, 16<<20))
	pipe.Close()
	if e := list.Wait(); err != nil || e != nil || len(b) >= 16<<20 || len(b) == 0 {
		return errors.New("empty, oversized or unavailable tree")
	}
	type entry struct {
		path, hash string
		mode       os.FileMode
	}
	var files []entry
	var input strings.Builder
	for _, row := range bytes.Split(b[:len(b)-1], []byte{0}) {
		meta, name, ok := strings.Cut(string(row), "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 || fields[1] != "blob" || !objectID.MatchString(fields[2]) || !filepath.IsLocal(name) || filepath.Clean(name) != name || len(files) >= 50000 {
			return errors.New("unsupported tree entry or too many files")
		}
		for _, part := range strings.Split(name, "/") {
			if strings.EqualFold(part, ".git") || part == "." {
				return errors.New("invalid tree path")
			}
		}
		mode := os.FileMode(0600)
		switch fields[0] {
		case "100644":
		case "100755":
			mode = 0700
		default:
			return errors.New("checks require regular files without symlinks or submodules")
		}
		files = append(files, entry{name, fields[2], mode})
		input.WriteString(fields[2] + "\n")
	}
	if err := os.Mkdir(dest, 0700); err != nil {
		return err
	}
	cmd := codeGitCommand(ctx, repo, "--no-replace-objects", "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(input.String())
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	r := bufio.NewReader(out)
	left := int64(256 << 20)
	for _, f := range files {
		line, err := r.ReadString('\n')
		var id, kind string
		var n int64
		if _, e := fmt.Sscan(line, &id, &kind, &n); e != nil || err != nil || kind != "blob" || id != f.hash || n < 0 || n > left {
			return errors.New("invalid blob or repository exceeds 256 MiB")
		}
		left -= n
		path := filepath.Join(dest, f.path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_EXCL|os.O_CREATE|os.O_WRONLY, f.mode)
		if err != nil {
			return err
		}
		_, e := io.CopyN(file, r, n)
		closeErr := file.Close()
		if sep, err := r.ReadByte(); e != nil || closeErr != nil || err != nil || sep != '\n' {
			return errors.New("incomplete blob copy")
		}
	}
	return cmd.Wait()
}
