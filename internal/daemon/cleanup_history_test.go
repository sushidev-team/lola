package daemon

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/session"
	"github.com/sushidev-team/lola/internal/sshstore"
	"github.com/sushidev-team/lola/internal/state"
)

func TestAdoptionKeepsEndedWorktreesOutOfSessions(t *testing.T) {
	for _, polluted := range []bool{false, true} {
		t.Run(map[bool]string{false: "ended", true: "previously resurrected"}[polluted], func(t *testing.T) {
			d, _ := talkFakeDaemon(t)
			s := talkSession(d, "finished", state.AgentIdle)
			s.Title = "Finished work"
			d.dropSession(s)
			want := sshstore.ReadEnded(d.home, s.ID)
			if want == nil {
				t.Fatal("missing ended history")
			}
			leftover := session.Session{ID: s.ID, Source: "native", Status: "dead"}
			if polluted {
				d.sessions.Upsert(leftover)
			}
			d.native = &fakeNative{adopted: []session.Session{leftover}}
			for restart := 0; restart < 2; restart++ {
				d.adoptNativeSessions(context.Background())
				d.sessions = session.NewStore(filepath.Join(d.home, "state"))
				if _, ok := d.sessions.Get(s.ID); ok {
					t.Fatal("ended worktree reappeared in persisted sessions")
				}
				if got := sshstore.ReadEnded(d.home, s.ID); !reflect.DeepEqual(got, want) {
					t.Fatalf("adoption changed ended history: %+v", got)
				}
			}
		})
	}
}

func TestAdoptionStillRecoversLiveAndUnknownWorktrees(t *testing.T) {
	d, _ := talkFakeDaemon(t)
	s := talkSession(d, "live", state.AgentIdle)
	d.dropSession(s)
	d.native = &fakeNative{adopted: []session.Session{
		{ID: "live", Source: "native", Status: "working"},
		{ID: "unknown", Source: "native", Status: "dead"},
		{ID: "orphan", Source: "native", Status: "orphaned"},
	}}
	d.adoptNativeSessions(context.Background())
	for _, id := range []string{"live", "unknown", "orphan"} {
		if _, ok := d.sessions.Get(id); !ok {
			t.Fatalf("adoption hid recoverable session %s", id)
		}
	}
}

func TestRetainedWorktreeAgesOutAcrossRestarts(t *testing.T) {
	d, _ := talkFakeDaemon(t)
	id := "lola-p1-fe-1"
	exit := time.Now().Add(-2 * sessionRetention).Truncate(time.Second)
	story, err := d.sshStore(id, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := story.Update(func(st *sshstore.State) error {
		st.AddEvent(protocol.SSHSystemEvent{Kind: protocol.SSHEventAgentExited}, exit)
		st.AddEvent(protocol.SSHSystemEvent{Kind: protocol.SSHEventReview}, time.Now())
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(d.home, "state")
	remaining := session.Session{ID: id, Source: "native", Project: "p1", TmuxName: id}
	remaining.SetAgentState(state.AgentDead, "", time.Now())
	nat := &fakeNative{adopted: []session.Session{remaining}}
	d.native = nat
	d.sessions.Upsert(remaining) // a previously rediscovered row with fresh LastSeen
	d.adoptNativeSessions(t.Context())
	// Even after the timeline loses its old exit, the folder stays retired.
	if err := story.Update(func(st *sshstore.State) error {
		st.Items = nil
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		d.sessions = session.NewStore(dir)
		if _, ok := d.sessions.Get(id); ok {
			t.Fatal("aged-out session still in persisted roster")
		}
		d.adoptNativeSessions(t.Context())
	}
	remaining.SetAgentState(state.AgentWorking, "", time.Now())
	nat.adopted = []session.Session{remaining}
	d.adoptNativeSessions(t.Context())
	d.sessions = session.NewStore(dir)
	if got, ok := d.sessions.Get(id); !ok || got.AgentState != state.AgentWorking {
		t.Fatalf("live pane failed to recover: %+v", got)
	}
}

func TestQuietObserverPrunesSettledDeadWorktree(t *testing.T) {
	d, _ := talkFakeDaemon(t)
	s := nativeSess("FE-1", "dead")
	s.LastSeen = time.Now().Add(-2 * sessionRetention)
	d.sessions.Adopt(s.ID, state.AgentDead, func(cur *session.Session, _ bool) bool {
		*cur = s
		return true
	})
	(&fakeObsSeams{}).install(d)
	d.observeNative(t.Context())
	if _, ok := d.sessions.Get(s.ID); ok {
		t.Fatal("dead worktree did not age out on a quiet observer pass")
	}
}

func TestAdoptionPreservesKnownExitAndRetentionClock(t *testing.T) {
	d, _ := talkFakeDaemon(t)
	s := nativeSess("FE-1", "working")
	exit := time.Now().Add(-time.Hour)
	s.SetAgentState(state.AgentExited, "", exit)
	d.sessions.Upsert(s)
	before, _ := d.sessions.Get(s.ID)
	d.native = &fakeNative{adopted: []session.Session{nativeSess("FE-1", "dead")}}
	for range 2 {
		d.adoptNativeSessions(t.Context())
		d.sessions = session.NewStore(filepath.Join(d.home, "state"))
		got, ok := d.sessions.Get(s.ID)
		if !ok || got.AgentState != state.AgentDead || !got.AgentStateSince.Equal(exit) || !got.LastSeen.Equal(before.LastSeen) {
			t.Fatalf("adoption moved exit or retention: exit=%v last seen=%v", got.AgentStateSince, got.LastSeen)
		}
	}
}

func TestAdoptionRepairsLegacyExitOnlyForRediscoveredWorktrees(t *testing.T) {
	now := time.Now()
	exit := now.Add(-14 * 24 * time.Hour)
	for _, tc := range []struct {
		name         string
		axis         state.AgentState
		lastActivity time.Time
		want         time.Time
	}{
		{"bare worktree rediscovered after exit", state.AgentDead, time.Time{}, exit},
		{"agent worked again", state.AgentDead, now.Add(-time.Hour), now},
		{"newly missing pane", state.AgentWorking, time.Time{}, now},
	} {
		t.Run(tc.name, func(t *testing.T) {
			previous := session.Session{AgentState: tc.axis, AgentStateSince: now, LastSeen: now, FirstSeen: now, LastActivityAt: tc.lastActivity}
			scanned := session.Session{AgentState: state.AgentDead, AgentStateSince: now}
			restoreExitTime(&scanned, &previous, true, exit)
			if !scanned.AgentStateSince.Equal(tc.want) {
				t.Fatalf("exit time %v, want %v", scanned.AgentStateSince, tc.want)
			}
			if tc.want.Equal(exit) {
				if !scanned.LastSeen.Equal(exit) {
					t.Fatal("legacy recovery also refreshed the retention clock")
				}
			}
		})
	}
}

func TestCleanupRediscoveredSessionPreservesHistory(t *testing.T) {
	d, _ := talkFakeDaemon(t)
	s := talkSession(d, "s1", state.AgentIdle)
	s.Title, s.Issue, s.Worktree = "Finished work", "FE-1", "/tmp/wt/s1"
	s.TranscriptSegments = []string{"segment.jsonl"}
	s.PR = openPR(412, "MERGEABLE", "", "pass")
	s.SetDelivery(state.DeliveryMerged, time.Now())
	d.dropSession(s)
	want := sshstore.ReadEnded(d.home, s.ID)
	if want == nil {
		t.Fatal("missing original history")
	}
	// Restart found a leftover folder after the full record had been dropped.
	leftover := session.Session{ID: s.ID, Source: "native", Issue: s.Issue}
	leftover.SetAgentState(state.AgentDead, "", time.Now())
	d.sessions.Upsert(leftover)
	d.dropSession(leftover)
	if got := sshstore.ReadEnded(d.home, s.ID); !reflect.DeepEqual(got, want) {
		t.Fatalf("history overwritten: got %+v, want %+v", got, want)
	}
	if events := talkEvents(t, d, s.ID, protocol.SSHEventSessionEnded); len(events) != 1 {
		t.Fatalf("duplicate ended events: %+v", events)
	}
}
