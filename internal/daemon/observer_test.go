package daemon

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/runtime"
	"github.com/sushidev-team/lola/internal/scm"
	"github.com/sushidev-team/lola/internal/session"
)

// fakeObsSeams installs a counting fake for the observer's scm (PR) seam.
// Nothing execs gh in these tests.
type fakeObsSeams struct {
	mu      sync.Mutex
	prCalls []string // "repo|branch"
	pr      *scm.PR
	prErr   error
}

func (f *fakeObsSeams) install(d *Daemon) {
	d.prForBranch = func(ctx context.Context, repo, branch string) (*scm.PR, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.prCalls = append(f.prCalls, repo+"|"+branch)
		if f.prErr != nil {
			return nil, f.prErr
		}
		if f.pr == nil {
			return nil, nil
		}
		pr := *f.pr
		return &pr, nil
	}
}

// counts returns (PR lookups, 0). The second value is retained so native-merge
// tests can keep their `pr, _ := seams.counts()` call shape.
func (f *fakeObsSeams) counts() (pr, _ int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.prCalls), 0
}

func findSession(t *testing.T, snap []session.Session, id string) session.Session {
	t.Helper()
	for _, s := range snap {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no session %q in snapshot %+v", id, snap)
	return session.Session{}
}

func TestObserveDiscoversPRForRecoveredSingleCheckout(t *testing.T) {
	d := newTestDaemon(t, nativeTestConfig(nativePoll("p1")), &linear.Fake{}, &fakeNative{})
	p := d.cfg.ProjectByName("p1")
	p.Path, p.Repo = gitRepo(t), "acme/api"
	s := nativeSess("FE-1", "dead")
	s.Kind, s.Repo, s.Branch, s.Worktree = session.KindPR, "", "", ""
	goalFixtureGit(t, p.Path, "worktree", "add", "-b", "feature/api", sessionWorktree(d.home, s))
	d.sessions.Upsert(s)
	seams := &fakeObsSeams{pr: &scm.PR{Number: 471, State: "OPEN"}}
	seams.install(d)
	d.observeNative(t.Context())
	got, _ := d.sessions.Get(s.ID)
	if len(seams.prCalls) != 1 || seams.prCalls[0] != "acme/api|feature/api" || got.PR == nil || got.PR.Number != 471 || got.Branch != "" {
		t.Fatalf("lookup %v, PR %+v, stored branch %q", seams.prCalls, got.PR, got.Branch)
	}
}

// --- Title backfill -----------------------------------------------------------

// Sessions spawned before Session.Title existed carry no title; the observer
// fetches it from Linear (once) so their list row is identifiable. Covers both
// the settled-dead record (committed via the Update early-return) and an alive
// one, and asserts the fetch is not repeated once the title is stored.
func TestObserveBackfillsMissingTitle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOLA_HOME", home)
	deadID := runtime.SessionID("p1", "OLD")
	liveID := runtime.SessionID("p1", "LIVE")
	now := time.Now().Format(time.RFC3339)
	stateDir := filepath.Join(home, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	blob := `[
	  {"id":"` + deadID + `","source":"native","project":"p1","issue":"OLD","issue_uuid":"uuid-old","status":"dead","first_seen":"` + now + `","last_seen":"` + now + `"},
	  {"id":"` + liveID + `","source":"native","project":"p1","issue":"LIVE","issue_uuid":"uuid-live","status":"working","first_seen":"` + now + `","last_seen":"` + now + `"}
	]`
	if err := os.WriteFile(filepath.Join(stateDir, "sessions.json"), []byte(blob), 0o600); err != nil {
		t.Fatal(err)
	}

	fake := &linear.Fake{TitleByIssue: map[string]string{
		"uuid-old":  "Old issue title",
		"uuid-live": "Live issue title",
	}}
	d := newDaemon(nativeTestConfig(nativePoll("p1")), fake, log.New(io.Discard, "", 0), home)
	d.native = &fakeNative{alive: map[string]bool{liveID: true}}
	d.paneTail = func(context.Context, string, int) (string, error) { return "", nil }
	(&fakeObsSeams{}).install(d)

	d.observe(context.Background())

	if got := findSession(t, d.sessions.Snapshot(), deadID).Title; got != "Old issue title" {
		t.Errorf("dead session title = %q, want backfilled from Linear", got)
	}
	if got := findSession(t, d.sessions.Snapshot(), liveID).Title; got != "Live issue title" {
		t.Errorf("live session title = %q, want backfilled from Linear", got)
	}
	// Persisted so a restart keeps it.
	reloaded := session.NewStore(stateDir)
	if got := findSession(t, reloaded.Snapshot(), deadID).Title; got != "Old issue title" {
		t.Errorf("persisted dead title = %q, want backfilled", got)
	}

	// A second cycle must NOT re-fetch: the title is stored now.
	before := countCalls(fake.CallNames(), "IssueTitle")
	d.observe(context.Background())
	if after := countCalls(fake.CallNames(), "IssueTitle"); after != before {
		t.Errorf("IssueTitle refetched after backfill: %d → %d", before, after)
	}
}

// --- Retention prune ----------------------------------------------------------

func TestObserveNativePrunesSessionsOlderThanRetention(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOLA_HOME", home)
	// Pre-seed the on-disk store with one stale (settled dead) and one fresh
	// (alive, working) native session before the daemon (and its store) is
	// constructed.
	staleID := runtime.SessionID("p1", "STALE")
	freshID := runtime.SessionID("p1", "FRESH")
	old := time.Now().Add(-25 * time.Hour).Format(time.RFC3339)
	fresh := time.Now().Add(-time.Minute).Format(time.RFC3339)
	stateDir := filepath.Join(home, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	blob := `[
	  {"id":"` + staleID + `","source":"native","project":"p1","issue":"STALE","status":"dead","first_seen":"` + old + `","last_seen":"` + old + `"},
	  {"id":"` + freshID + `","source":"native","project":"p1","issue":"FRESH","status":"working","first_seen":"` + fresh + `","last_seen":"` + fresh + `"}
	]`
	if err := os.WriteFile(filepath.Join(stateDir, "sessions.json"), []byte(blob), 0o600); err != nil {
		t.Fatal(err)
	}

	d := newDaemon(nativeTestConfig(nativePoll("p1")), &linear.Fake{}, log.New(io.Discard, "", 0), home)
	d.native = &fakeNative{alive: map[string]bool{freshID: true}} // stale pane gone, fresh alive
	(&fakeObsSeams{}).install(d)

	d.observe(context.Background())

	snap := d.sessions.Snapshot()
	if len(snap) != 1 || snap[0].ID != freshID {
		t.Fatalf("snapshot after prune = %+v, want only the fresh session", snap)
	}
}

// --- Shutdown stops the loop --------------------------------------------------

func TestObserveLoopStopsOnShutdown(t *testing.T) {
	d := newTestDaemon(t, nativeTestConfig(nativePoll("p1")), &linear.Fake{}, &fakeNative{})
	(&fakeObsSeams{}).install(d)

	ctx, cancel := context.WithCancel(context.Background())
	d.wg.Add(1)
	go d.observeLoop(ctx)
	cancel()

	done := make(chan struct{})
	go func() {
		d.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("observeLoop did not stop on shutdown (goroutine leak)")
	}
}

// --- Age formatting -------------------------------------------------------------

func TestFormatAgo(t *testing.T) {
	for _, c := range []struct {
		d    time.Duration
		want string
	}{
		{-time.Second, "<1m"},
		{59 * time.Second, "<1m"},
		{5 * time.Minute, "5m"},
		{10*time.Hour + 51*time.Minute, "10h"},
		{50 * time.Hour, "2d"},
	} {
		if got := formatAgo(c.d); got != c.want {
			t.Errorf("formatAgo(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}
