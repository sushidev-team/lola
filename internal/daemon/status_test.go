package daemon

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/sushidev-team/lola/internal/linear"
)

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
