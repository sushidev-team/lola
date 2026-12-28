package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/work"
)

func workRequest(d *Daemon, a work.Change) protocol.Response {
	b, _ := json.Marshal(a)
	return d.handle(context.Background(), protocol.Request{Cmd: "workChange", Args: b})
}
func workFixture(t *testing.T) (*Daemon, *fakeNative, func(work.Change) *work.Image) {
	t.Helper()
	nat := &fakeNative{}
	cfg := nativeTestConfig(nativePoll("nori"), nativePoll("donso"))
	cfg.Defaults.GlobalCap = 4
	d := newTestDaemon(t, cfg, &linear.Fake{}, nat)
	i := 0
	apply := func(a work.Change) *work.Image {
		t.Helper()
		i++
		if a.Request == "" {
			a.Request = fmt.Sprint(i)
		}
		if a.TicketID != "" && a.Rev == 0 {
			a.Rev = d.workStore.View().Ticket(a.TicketID).Rev
		}
		if r := workRequest(d, a); !r.OK {
			t.Fatal(a.Op, r.Error)
		}
		return d.workStore.View()
	}
	apply(work.Change{Op: "manager", Manager: work.Manager{Name: "Delivery", Projects: []string{"nori", "donso"}, Memory: "private instructions"}})
	return d, nat, apply
}
func fixtureTicket() work.Ticket {
	return work.Ticket{Title: "Fix retries", Manager: "manager-1", Projects: []string{"nori"}, Brief: "Retry edits", Criteria: "Preserve IDs", Agent: "codex"}
}

func TestWorkMultirepoPlanAndRecovery(t *testing.T) {
	d, nat, apply := workFixture(t)
	d.planSummarize = func(ctx context.Context, instruction, input string) (string, error) {
		if !strings.Contains(input, "both projects") {
			t.Error(input)
		}
		return `{"title":"Sync","criteria":"compatible","steps":[{"project":"nori","title":"Server","criteria":"idempotent","brief":"Add checks"},{"project":"donso","title":"Client","criteria":"retains IDs","brief":"Keep IDs"},{"project":"donso","title":"Verify","criteria":"both directions","brief":"Run integration tests","after":[1,2]}]}`, nil
	}
	apply(work.Change{Op: "plan", ManagerID: "manager-1", Text: "both projects"})
	pass := func() { d.workPass(context.Background()); d.wg.Wait() }
	pass()
	x := d.workStore.View()
	if len(x.Tickets) != 4 || len(nat.manualAgentCalls()) != 0 || x.Managers[0].Busy {
		t.Fatalf("expected 4 unstarted tickets: %+v", x)
	}
	start := work.Change{Op: "start", TicketID: "LOL-1", Rev: x.Tickets[0].Rev, Request: "same"}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if r := workRequest(d, start); !r.OK {
				t.Error(r.Error)
			}
		})
	}
	wg.Wait()
	pass()
	pass()
	if len(nat.manualAgentCalls()) != 2 {
		t.Fatal(nat.manualAgentCalls())
	}
	x = d.workStore.View()
	if !strings.Contains(x.Ticket("LOL-4").Reason, "LOL-2") {
		t.Fatal(x.Ticket("LOL-4"))
	}
	for _, id := range []string{"LOL-2", "LOL-3"} {
		apply(work.Change{Op: "review", TicketID: id, Text: "reviewed"})
		apply(work.Change{Op: "done", TicketID: id, Text: "checked in preview"})
	}
	pass()
	if len(nat.manualAgentCalls()) != 3 {
		t.Fatal(nat.manualAgentCalls())
	}
	reopened, err := work.Open(filepath.Join(d.home, "state", "work.json"))
	if err != nil {
		t.Fatal(err)
	}
	d.workStore = reopened
	pass()
	if len(nat.manualAgentCalls()) != 3 {
		t.Fatal("restart repeated a launch")
	}
	if r := workRequest(d, work.Change{Op: "done", Request: "too-early", TicketID: "LOL-1", Rev: reopened.View().Ticket("LOL-1").Rev, Text: "ok"}); r.OK {
		t.Error("accepted an unfinished plan")
	}
}

func TestWorkGatesAndMobile(t *testing.T) {
	d, nat, apply := workFixture(t)
	x := apply(work.Change{Op: "ticket", Ticket: fixtureTicket()})
	rev := x.Tickets[0].Rev
	apply(work.Change{Op: "start", TicketID: "LOL-1", Rev: rev})
	if r := workRequest(d, work.Change{Op: "start", TicketID: "LOL-1", Rev: rev, Request: "stale"}); r.OK {
		t.Error("stale revision succeeded")
	}
	release, ok := d.reserveSlots("nori", 4, noProjectCap, 4)
	if !ok {
		t.Fatal("capacity")
	}
	d.workPass(context.Background())
	release()
	if len(nat.manualAgentCalls()) != 0 {
		t.Fatal("cap bypassed")
	}
	apply(work.Change{Op: "pause", ManagerID: "manager-1", Rev: 1})
	d.workPass(context.Background())
	if len(nat.manualAgentCalls()) != 0 {
		t.Fatal("pause bypassed")
	}
	apply(work.Change{Op: "resume", ManagerID: "manager-1", Rev: 2})
	d.cfg.Projects[0].Path += "/different"
	d.workPass(context.Background())
	if len(nat.manualAgentCalls()) != 0 {
		t.Fatal("stale permission reused")
	}
	r := d.handleRemote(context.Background(), protocol.Request{Cmd: "work"})
	if !r.OK || strings.Contains(string(r.Data), "private instructions") || strings.Contains(string(r.Data), "Retry edits") {
		t.Fatal(string(r.Data), r.Error)
	}
	if d.handleRemote(context.Background(), protocol.Request{Cmd: "workChange"}).OK {
		t.Error("remote mutation permitted")
	}
}

func TestWorkBadProposalIsAtomic(t *testing.T) {
	d, nat, apply := workFixture(t)
	d.planSummarize = func(context.Context, string, string) (string, error) {
		return `{"title":"Try","steps":[{"project":"nori","title":"ok","brief":"a","criteria":"a"},{"project":"outsider","title":"no","brief":"b","criteria":"b"}]}`, nil
	}
	apply(work.Change{Op: "plan", ManagerID: "manager-1", Text: "test"})
	d.workPass(context.Background())
	d.wg.Wait()
	v := d.workStore.View()
	if len(v.Tickets) > 0 || v.Managers[0].Busy || v.Events[len(v.Events)-1].Kind != "error" || len(nat.manualAgentCalls()) != 0 {
		t.Fatal("invalid plan executed or partially retained", v)
	}
}

func TestWorkReadOnlyPreservesHistory(t *testing.T) {
	d, _, _ := workFixture(t)
	d.workReadOnly = true
	if r := workRequest(d, work.Change{Op: "ticket", Ticket: fixtureTicket(), Request: "edit"}); r.OK || !strings.Contains(r.Error, "read-only") {
		t.Fatalf("accepted edit %v", r)
	}
	if r := d.handle(context.Background(), protocol.Request{Cmd: "work"}); !r.OK || !strings.Contains(string(r.Data), "Delivery") {
		t.Fatalf("history unavailable: %v", r)
	}
}
