package daemon

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/work"
)

func TestStatusWorkVersionLocalOnly(t *testing.T) {
	d, _, apply := workFixture(t)
	ctx := context.Background()
	req := protocol.Request{Cmd: "status"}
	localVersion := func() int {
		t.Helper()
		resp := d.handle(ctx, req)
		var status protocol.StatusData
		if !resp.OK || json.Unmarshal(resp.Data, &status) != nil {
			t.Fatalf("local status failed: %+v", resp)
		}
		if strings.Contains(string(resp.Data), "private instructions") || strings.Contains(string(resp.Data), "private chat") {
			t.Fatal("local status exposed manager content")
		}
		if status.WorkDefaultAgent != d.cfg.AgentForProject("") {
			t.Fatalf("manager default = %q, want %q", status.WorkDefaultAgent, d.cfg.AgentForProject(""))
		}
		return status.WorkVersion
	}
	before := localVersion()
	if before <= 0 || before != d.workStore.View().Version {
		t.Fatalf("unexpected initial Work version %d", before)
	}
	updated := apply(work.Change{Op: "chat", ManagerID: "manager-1", Text: "private chat"})
	if got := localVersion(); got <= before || got != updated.Version {
		t.Fatalf("Work version after chat = %d, want %d", got, updated.Version)
	}
	d.cfg.Defaults.Agent = "codex"
	if got := localVersion(); got != updated.Version {
		t.Fatal("a provider change alone should not change the Work version")
	}
	if resp := d.handleRemote(ctx, req); !resp.OK || strings.Contains(string(resp.Data), "workVersion") || strings.Contains(string(resp.Data), "workDefaultAgent") {
		t.Fatalf("unexpected phone status: %+v", resp)
	}
	if shared := d.statusData(ctx); shared.WorkVersion != 0 || shared.WorkDefaultAgent != "" {
		t.Fatal("shared phone watch payload includes Work hints")
	}
}

func TestStatusOmitsUnavailableWorkVersion(t *testing.T) {
	d := newTestDaemon(t, testConfig(), &linear.Fake{}, &fakeNative{})
	for _, store := range []*work.Store{d.workStore, nil} {
		d.workStore = store
		resp := d.handle(context.Background(), protocol.Request{Cmd: "status"})
		if !resp.OK || strings.Contains(string(resp.Data), "workVersion") {
			t.Fatalf("expected no workVersion for empty or unavailable store: %+v", resp)
		}
	}
}

// cmd=status names the MACHINE, because a phone reaches the same Mac on a
// different address at home and at the office — an address is a poor name for
// it and a stale one is worse. It travels on an authenticated answer, never in
// the mDNS advertisement, which deliberately carries no hostname at all.
func TestStatusNamesTheMachine(t *testing.T) {
	want, err := os.Hostname()
	if err != nil {
		t.Skip("this machine has no hostname to compare against")
	}
	want = strings.TrimSuffix(strings.TrimSpace(want), ".local")
	if got := machineName(); got != want {
		t.Errorf("machineName() = %q, want %q", got, want)
	}
	if strings.HasSuffix(machineName(), ".local") {
		t.Error("the mDNS suffix is plumbing, not part of the name")
	}
}

func TestLocalHealthAndBrowseOnlyLinear(t *testing.T) {
	t.Setenv("LINEAR_API_KEY", "ambient")
	cfg := testConfig()
	d := newTestDaemon(t, cfg, &linear.Fake{}, &fakeNative{})
	d.invalidateLinear()
	ctx := context.Background()
	if sd := d.statusData(ctx); !sd.LinearDisabled || sd.LinearOK || len(sd.Polls) != 0 {
		t.Fatalf("unexpected local health %+v", sd)
	}
	if _, err := d.ensureLinear(); err == nil || d.linearKey() != "" {
		t.Fatal("ambient credential opted into Linear")
	}

	p := seenPoll("web")
	p.Enabled = false
	cfg.Projects = append(cfg.Projects, p)
	cfg.Linear.APIKeyEnv = "LINEAR_API_KEY"
	if _, err := d.ensureLinear(); err != nil {
		t.Fatal(err)
	}
	d.syncWorkers(ctx)
	if sd := d.statusData(ctx); sd.LinearDisabled || !sd.LinearOK || len(sd.Polls) != 1 || sd.Polls[0].Enabled || len(d.workers) != 0 {
		t.Fatalf("connecting Linear started pickup: %+v", sd)
	}
}
