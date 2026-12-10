package daemon

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/config"
	"github.com/sushidev-team/lola/internal/tmux"
)

func TestWorktreeInventoryRevalidatesBeforeRemoval(t *testing.T) {
	d, _ := talkFakeDaemon(t)
	p := d.cfg.ProjectByName("p1")
	p.Path, p.DefaultBranch = gitRepo(t), "main"
	ctx := context.Background()
	var panes []tmux.Session
	d.listTmuxSessions = func(context.Context) ([]tmux.Session, error) { return panes, nil }
	add := func(id string) string {
		path := filepath.Join(d.home, "worktrees", p.Name, id)
		goalFixtureGit(t, p.Path, "worktree", "add", "-b", id, path)
		return path
	}
	ended := nativeSess("FE-1", "merged")
	ended.Worktree = add(ended.ID)
	d.recordEnded(ended)
	orphanID := "lola-p1-forgotten"
	orphan := add(orphanID)
	old := time.Now().Add(-oldWorktreeAge - time.Hour)
	if err := os.Chtimes(orphan, old, old); err != nil {
		t.Fatal(err)
	}
	add("lola-p1-launching")
	live := nativeSess("FE-2", "working")
	live.Worktree = add(live.ID)
	d.sessions.Upsert(live)
	locked := add("lola-p1-locked")
	goalFixtureGit(t, p.Path, "worktree", "lock", locked)
	items, err := d.scanWorktrees(ctx)
	if err != nil || len(items) != 2 {
		t.Fatalf("scan: %+v %v", items, err)
	}
	var merged, unknown cleanupEntry
	for _, item := range items {
		switch item.Path {
		case ended.Worktree:
			merged = item
		case orphan:
			unknown = item
		}
	}
	if merged.Reason != "Merged" || unknown.Reason != "Unverified" || merged.Bytes == 0 || unknown.Token == "" {
		t.Fatalf("classifications: %+v", items)
	}
	d.cleanup.items = items
	if err = d.removeCleanupWorktree(ctx, unknown.Token, false); err == nil {
		t.Fatal("unverified checkout removed without consent")
	}
	panes = []tmux.Session{{Name: orphanID + "-dev-1"}}
	if err = d.removeCleanupWorktree(ctx, unknown.Token, true); err == nil {
		t.Fatal("removed with terminal open")
	}
	panes = nil
	if err = os.WriteFile(filepath.Join(merged.Path, "draft"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = d.removeCleanupWorktree(ctx, merged.Token, true); err == nil {
		t.Fatal("force bypassed changed status")
	}
	if err = d.removeCleanupWorktree(ctx, unknown.Token, true); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("worktree remained: %v", err)
	}
	goalFixtureGit(t, p.Path, "show-ref", "--verify", "refs/heads/"+orphanID)
	if err = d.removeCleanupWorktree(ctx, unknown.Token, true); err == nil {
		t.Fatal("used removal token twice")
	}
	if _, err = os.Stat(filepath.Join(merged.Path, "draft")); err != nil {
		t.Fatal(err)
	}
}

func TestWorktreeInventoryRemovesOnlyTheReviewedStackMember(t *testing.T) {
	for _, history := range []bool{false, true} {
		name := "expired history"
		if history {
			name = "ended stack"
		}
		t.Run(name, func(t *testing.T) {
			d, _ := talkFakeDaemon(t)
			ctx := context.Background()
			d.cfg.ProjectByName("p1").Kind = config.ProjectKindStack
			member := config.Project{Name: "app", Stack: "p1", Path: gitRepo(t), DefaultBranch: "main"}
			d.cfg.Projects = append(d.cfg.Projects, member)
			s := nativeSess("CE-104", "merged")
			s.Stack = true
			s.Worktree = filepath.Join(d.home, "worktrees", "p1", s.ID)
			path := filepath.Join(s.Worktree, member.Name)
			goalFixtureGit(t, member.Path, "worktree", "add", "-b", "topic", path)
			sibling := filepath.Join(s.Worktree, "other")
			if err := os.Mkdir(sibling, 0700); err != nil {
				t.Fatal(err)
			}
			var panes []tmux.Session
			d.listTmuxSessions = func(context.Context) ([]tmux.Session, error) { return panes, nil }
			if history {
				d.recordEnded(s)
			} else {
				if items, err := d.scanWorktrees(ctx); err != nil || len(items) != 0 {
					t.Fatalf("fresh unrecorded member: %+v %v", items, err)
				}
				old := time.Now().Add(-oldWorktreeAge - time.Hour)
				if err := os.Chtimes(path, old, old); err != nil {
					t.Fatal(err)
				}
			}
			items, err := d.scanWorktrees(ctx)
			if err != nil || len(items) != 1 || items[0].Path != path || items[0].Reason != "Unverified" || items[0].ended != history {
				t.Fatalf("scan: %+v %v", items, err)
			}
			item := items[0]
			d.cleanup.items = items
			if err := d.removeCleanupWorktree(ctx, item.Token, false); err == nil {
				t.Fatal("discard confirmation required")
			}
			panes = []tmux.Session{{Name: s.ID + "-dev-1"}}
			if err := d.removeCleanupWorktree(ctx, item.Token, true); err == nil {
				t.Fatal("removed a stack with a live terminal")
			}
			panes = nil
			d.sessions.Upsert(s)
			if err := d.removeCleanupWorktree(ctx, item.Token, true); err == nil {
				t.Fatal("removed a reopened stack")
			}
			d.sessions.Delete(s.ID)
			if err := d.removeCleanupWorktree(ctx, item.Token, true); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("member remained: %v", err)
			}
			if _, err := os.Stat(sibling); err != nil {
				t.Fatal(err)
			}
			goalFixtureGit(t, member.Path, "show-ref", "--verify", "refs/heads/topic")
		})
	}
}

func TestMergedCleanupDailyRetryPinsBranchAndReschedules(t *testing.T) {
	d, n, seams, s := mergedFailingCleanup(t)
	p := d.cfg.ProjectByName(s.Project)
	p.Path = gitRepo(t)
	s.Worktree = filepath.Join(d.home, "worktrees", p.Name, s.ID)
	goalFixtureGit(t, p.Path, "worktree", "add", "-b", s.Branch, s.Worktree)
	s.PR.HeadSHA = goalFixtureGit(t, p.Path, "rev-parse", "HEAD")
	s.CleanupFailures = maxCleanupAttempts
	s.DeliverySince = time.Now().Add(-48 * time.Hour)
	d.sessions.Upsert(s)
	d.listTmuxSessions = func(context.Context) ([]tmux.Session, error) { return nil, nil }
	d.react(context.Background(), s)
	if len(n.killCalls()) != 1 || n.killCalls()[0].force || seams.noteCount() != 0 {
		t.Fatal("daily retry must be non-forced and quiet")
	}
	cur, _ := d.sessions.Get(s.ID)
	if time.Until(cur.CleanupRetryAt) < 23*time.Hour {
		t.Fatal("did not reschedule")
	}
	d.react(context.Background(), cur)
	if len(n.killCalls()) != 1 {
		t.Fatal("retried again immediately")
	}
	goalFixtureGit(t, s.Worktree, "commit", "--allow-empty", "-m", "new work")
	cur.CleanupRetryAt = time.Now().Add(-time.Minute)
	d.sessions.Upsert(cur)
	d.react(context.Background(), cur)
	if len(n.killCalls()) != 1 {
		t.Fatal("retried after local head advanced")
	}
}

func TestWorktreeScanCoalescesAndStops(t *testing.T) {
	d, _ := talkFakeDaemon(t)
	started, release := make(chan struct{}), make(chan struct{})
	d.listTmuxSessions = func(context.Context) ([]tmux.Session, error) {
		close(started)
		<-release
		return nil, errors.New("tmux unavailable")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.wg.Add(1)
	go d.worktreeScanLoop(ctx)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("startup scan did not run")
	}
	for range 4 {
		d.requestWorktreeScan()
	}
	if !d.worktreeCleanupData().Running || len(d.cleanup.request) > 0 {
		t.Fatal("manual requests duplicated the active scan")
	}
	close(release)
	cancel()
	d.wg.Wait()
	if data := d.worktreeCleanupData(); data.Running || data.Error == "" {
		t.Fatalf("failed scan state: %+v", data)
	}
}
