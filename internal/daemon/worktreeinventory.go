package daemon

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/projectgit"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/sshstore"
	"github.com/sushidev-team/lola/internal/worktree"
)

const oldWorktreeAge = 14 * 24 * time.Hour

type cleanupEntry struct {
	protocol.WorktreeCandidate
	info        os.FileInfo
	tree        projectgit.Worktree
	repo        string
	projectName string
	sessionID   string
	stackMember bool
	ended       bool
}

type worktreeInventory struct {
	mu        sync.Mutex // snapshots only; no filesystem work while held
	operation sync.Mutex // one scan or removal at a time
	request   chan struct{}
	running   bool
	items     []cleanupEntry
	err       string
}

func (d *Daemon) requestWorktreeScan() {
	c := &d.cleanup
	c.mu.Lock()
	if c.request != nil && !c.running {
		c.running = true
		c.request <- struct{}{}
	}
	c.mu.Unlock()
	d.watch.PokeGlobal(pokeStatus)
}

func (d *Daemon) worktreeScanLoop(ctx context.Context) {
	defer d.wg.Done()
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	d.requestWorktreeScan()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.requestWorktreeScan()
		case <-d.cleanup.request:
			c := &d.cleanup
			c.operation.Lock()
			items, err := d.scanWorktrees(ctx)
			c.mu.Lock()
			c.items, c.running, c.err = items, false, ""
			if err != nil {
				c.err = err.Error()
			}
			c.mu.Unlock()
			c.operation.Unlock()
			d.watch.PokeGlobal(pokeStatus)
		}
	}
}

func (d *Daemon) worktreeCleanupData() protocol.WorktreeCleanupData {
	c := &d.cleanup
	c.mu.Lock()
	defer c.mu.Unlock()
	items := make([]protocol.WorktreeCandidate, len(c.items))
	for i := range c.items {
		items[i] = c.items[i].WorktreeCandidate
	}
	return protocol.WorktreeCleanupData{Running: c.running, Items: items, Error: c.err}
}

// Inspect managed session checkouts and registered members of stack sessions.
// Older, expired history requires independent registration in the original repo.
func (d *Daemon) scanWorktrees(ctx context.Context) ([]cleanupEntry, error) {
	d.mu.Lock()
	projects := slices.Clone(d.cfg.Projects)
	d.mu.Unlock()
	var items []cleanupEntry
	var skipped []string
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	names, err := d.livePaneNames(probe)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("Couldn't check open terminals: %w", err)
	}
	for _, p := range projects {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if p.IsStack() {
			continue
		}
		// A member can also have standalone checkouts from before it joined
		// the stack. Inspect both layouts against the member's original repo.
		type target struct {
			id     string
			member bool
		}
		var targets []target
		for _, owner := range []string{p.Name, p.Stack} {
			if owner == "" {
				continue
			}
			dirs, err := os.ReadDir(filepath.Join(d.home, "worktrees", owner))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				skipped = append(skipped, p.DisplayName())
				continue
			}
			for _, dir := range dirs {
				if dir.IsDir() {
					targets = append(targets, target{id: dir.Name(), member: owner == p.Stack})
				}
			}
		}
		if len(targets) == 0 {
			continue
		}
		if !filepath.IsAbs(p.Path) || d.projectGitBlocked(p.Path) {
			skipped = append(skipped, p.DisplayName())
			continue
		}
		probe, cancel := context.WithTimeout(ctx, 15*time.Second)
		trees, err := (projectgit.Client{}).Worktrees(probe, p.Path)
		cancel()
		if err != nil {
			skipped = append(skipped, p.DisplayName())
			continue
		}
		for _, target := range targets {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			probe, cancel := context.WithTimeout(ctx, 15*time.Second)
			item := d.inspectCleanupEntry(probe, p, target.id, target.member, trees, names)
			cancel()
			if item == nil {
				continue
			}
			item.Bytes = worktreeDiskBytes(ctx, item.Path)
			item.Token = rand.Text()
			items = append(items, *item)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Bytes > items[j].Bytes || items[i].Bytes == items[j].Bytes && items[i].Path < items[j].Path
	})
	if len(skipped) > 0 {
		return items, fmt.Errorf("Couldn't scan %s.", strings.Join(skipped, ", "))
	}
	return items, nil
}

func worktreeDiskBytes(ctx context.Context, path string) int64 {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "du", "-skx", path).Output()
	fields := strings.Fields(string(out))
	if err != nil || len(fields) == 0 {
		return 0
	}
	kb, _ := strconv.ParseInt(fields[0], 10, 64)
	return kb * 1024
}

func (d *Daemon) inspectCleanupEntry(ctx context.Context, p config.Project, id string, member bool, trees []projectgit.Worktree, names []string) *cleanupEntry {
	owner := p.Name
	if member {
		owner = p.Stack
	}
	if !sshstore.ValidSession(owner) || !sshstore.ValidSession(p.Name) || p.IsStack() || !sshstore.ValidSession(id) || !strings.HasPrefix(id, "lola-"+owner+"-") {
		return nil
	}
	relative := filepath.Join(owner, id)
	sessionDir := filepath.Join(d.home, "worktrees", relative)
	if member {
		relative = filepath.Join(relative, p.Name)
	}
	path := filepath.Join(d.home, "worktrees", relative)
	root, err := filepath.EvalSymlinks(filepath.Join(d.home, "worktrees"))
	if err != nil {
		return nil
	}
	actual, err := filepath.EvalSymlinks(path)
	if err != nil || actual != filepath.Join(root, relative) {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || d.cleanupInUse(filepath.Join(root, owner, id), id, names) {
		return nil
	}
	var tree projectgit.Worktree
	for i, t := range trees {
		tp := gitCanonical(t.Path)
		if tp == actual {
			if i == 0 || t.Locked || t.Prunable || t.Head == "" {
				return nil
			}
			tree = t
		} else if gitWithin(tp, actual) { // contains another checkout
			return nil
		}
	}
	ended := sshstore.ReadEnded(d.home, id)
	if ended != nil && (ended.ID != id || ended.Project != owner || ended.KeptWorktree != sessionDir) {
		return nil
	}
	if (member || ended == nil) && tree.Path == "" {
		return nil
	}
	old := time.Since(info.ModTime()) >= oldWorktreeAge
	merged := tree.Head != "" && (projectgit.Client{}).HeadInDefault(ctx, p.Path, tree.Head, p.DefaultBranch)
	title := tree.Branch
	if title == "" {
		title = strings.TrimPrefix(id, "lola-"+owner+"-")
	}
	if ended != nil {
		old = time.Since(ended.EndedAt) >= oldWorktreeAge
		merged = merged || (ended.MergedHead != "" && ended.MergedHead == tree.Head)
		if ended.Title != "" {
			title = ended.Title
		}
		// A squash merge need not be an ancestor. The recorded merge makes
		// this worth reviewing, even if the branch has since moved on.
		if !old && !merged && !strings.HasPrefix(ended.Reason, fmt.Sprintf("PR #%d merged", ended.PRNumber)) {
			return nil
		}
	} else if !old { // A fresh unrecorded tree may still be launching.
		return nil
	}
	reason := "Unverified"
	verifiable := false
	if !member && tree.Path != "" && ended != nil {
		_, verifiable = endedGitIsolation(path, ended)
	}
	if verifiable {
		dirty, err := (&worktree.Manager{}).Dirty(ctx, path)
		switch {
		case err != nil:
		case dirty:
			reason = "Changes"
		case merged:
			reason = "Merged"
		case tree.Branch == "":
			reason = "Detached"
		default:
			reason = "Unmerged"
		}
	}
	return &cleanupEntry{WorktreeCandidate: protocol.WorktreeCandidate{Path: path, Project: p.DisplayName(), Title: title, Reason: reason}, info: info, repo: p.Path, projectName: p.Name, sessionID: id, stackMember: member, tree: tree, ended: ended != nil}
}

func (d *Daemon) cleanupInUse(path, id string, names []string) bool {
	for _, name := range names {
		if name == id || strings.HasPrefix(name, id+"-") || strings.HasPrefix(name, id+"~") {
			return true
		}
	}
	d.mu.Lock()
	projects := slices.Clone(d.cfg.Projects)
	d.mu.Unlock()
	for _, p := range projects {
		if p.Path != "" && endedPathOverlaps(gitCanonical(p.Path), path) {
			return true
		}
	}
	return currentWorktreeOverlap(d.home, path, id, d.sessions.Snapshot())
}

func currentWorktreeOverlap(home, path, id string, sessions []session.Session) bool {
	for _, s := range sessions {
		if s.ID == id {
			return true
		}
		paths := []string{sessionWorktree(home, s), s.AgentCWD}
		for _, a := range s.Apps {
			paths = append(paths, a.Worktree)
		}
		for _, other := range paths {
			if other != "" && endedPathOverlaps(path, gitCanonical(other)) {
				return true
			}
		}
	}
	return false
}

func (d *Daemon) removeCleanupWorktree(ctx context.Context, token string, discard bool) error {
	c := &d.cleanup
	if !c.operation.TryLock() {
		return errors.New("A worktree operation is running. Try again when it finishes.")
	}
	defer c.operation.Unlock()
	c.mu.Lock()
	index := slices.IndexFunc(c.items, func(e cleanupEntry) bool { return e.Token == token })
	if index < 0 {
		c.mu.Unlock()
		return errors.New("The inventory changed. Review the latest scan.")
	}
	item := c.items[index]
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, killExecTimeout)
	defer cancel()
	d.mu.Lock()
	p := d.cfg.ProjectByName(item.projectName)
	d.mu.Unlock()
	if p == nil || p.Path != item.repo || d.projectGitBlocked(p.Path) {
		return errors.New("The project changed. Scan again.")
	}
	names, err := d.livePaneNames(ctx)
	if err != nil {
		return err
	}
	trees, err := (projectgit.Client{}).Worktrees(ctx, p.Path)
	if err != nil {
		return err
	}
	id := item.sessionID
	now := d.inspectCleanupEntry(ctx, *p, id, item.stackMember, trees, names)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if now == nil || now.Path != item.Path || now.tree != item.tree || !os.SameFile(now.info, item.info) || now.ended != item.ended || now.Reason != item.Reason {
		return errors.New("The worktree changed or is in use. Scan again.")
	}
	needsDiscard := item.Reason == "Unverified" || item.Reason == "Changes" || item.Reason == "Detached"
	if needsDiscard && !discard {
		return errors.New("Confirm discarding local work before removing this checkout.")
	}
	if item.ended && !item.stackMember {
		// Detached commits need explicit consent, but the files were clean at
		// review. Keep the runtime's dirty check for this and every clean row.
		force := discard && (item.Reason == "Changes" || item.Reason == "Unverified")
		_, err = d.handleRemoveEndedWorktree(ctx, id, item.Path, force)
	} else {
		err = (projectgit.Client{}).DiscardRegisteredCheckout(ctx, p.Path, item.Path)
	}
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.items = slices.Delete(c.items, index, index+1)
	c.mu.Unlock()
	d.watch.PokeGlobal(pokeStatus)
	return nil
}

// A human may have reused a branch or reopened a terminal since yesterday.
// Check from the configured repository, even when the target was sandboxed.
func (d *Daemon) verifyDailyCleanup(ctx context.Context, s session.Session, p *config.Project, path string) error {
	if p == nil || !filepath.IsAbs(p.Path) || d.projectGitBlocked(p.Path) || s.PR == nil || s.PR.State != "MERGED" || s.PR.HeadSHA == "" {
		return errors.New("cannot verify merged checkout")
	}
	if s.OwnsBranch() && (s.Branch == "" || s.Branch == p.DefaultBranch || s.Branch == s.PR.BaseRef) {
		return errors.New("refusing cleanup of a base or unknown branch")
	}
	names, err := d.livePaneNames(ctx)
	if err != nil {
		return err
	}
	for _, name := range names {
		if name == s.TmuxName || name == s.ID || strings.HasPrefix(name, s.ID+"-") || strings.HasPrefix(name, s.ID+"~") {
			return errors.New("session terminals are open")
		}
	}
	others := slices.DeleteFunc(d.sessions.Snapshot(), func(other session.Session) bool { return other.ID == s.ID })
	if currentWorktreeOverlap(d.home, gitCanonical(path), s.ID, others) {
		return errors.New("another session is using the checkout")
	}
	client := projectgit.Client{}
	trees, err := client.Worktrees(ctx, p.Path)
	if err != nil {
		return err
	}
	for i, tree := range trees {
		if gitCanonical(tree.Path) != gitCanonical(path) {
			continue
		}
		root, err := filepath.EvalSymlinks(filepath.Join(d.home, "worktrees"))
		if err != nil || gitCanonical(path) != filepath.Join(root, p.Name, s.ID) {
			return errors.New("worktree path changed")
		}
		if i == 0 || tree.Locked || tree.Prunable || tree.Head != s.PR.HeadSHA || (s.OwnsBranch() && tree.Branch != s.Branch) {
			return errors.New("checkout changed since the PR merged")
		}
		return nil
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return errors.New("cannot verify worktree registration")
	}
	// Local removal may already have succeeded before a remote branch cleanup
	// failed. Never let that retry delete a new branch of the same name.
	if s.OwnsBranch() && s.Branch != "" {
		return client.RequireAbsentBranch(ctx, p.Path, s.Branch)
	}
	return nil
}
