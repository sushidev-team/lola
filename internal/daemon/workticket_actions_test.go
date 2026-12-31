package daemon

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/work"
)

func TestWorkTicketActionsDesktopRPC(t *testing.T) {
	d, nat, apply := workFixture(t)
	tracker := &linear.Fake{}
	d.lin = tracker
	for _, title := range []string{"First", "Second", "Unselected"} {
		ticket := fixtureTicket()
		ticket.Title = title
		apply(work.Change{Op: "ticket", Ticket: ticket})
	}
	// Use the desktop wire shape, including partial ticket bodies. A replay
	// of either mutation must return the receipt without a second commit.
	desktop := func(raw string) protocol.Request {
		t.Helper()
		req := protocol.Request{Cmd: "workChange", Args: json.RawMessage(raw)}
		before := d.workStore.View()
		if d.handleRemote(t.Context(), req).OK || d.workStore.View() != before {
			t.Fatal("phone accepted a Work mutation", raw)
		}
		d.workReadOnly = true
		if d.handle(t.Context(), req).OK || d.workStore.View() != before {
			t.Fatal("read-only daemon accepted a Work mutation", raw)
		}
		d.workReadOnly = false
		for range 2 {
			r := d.handle(t.Context(), req)
			var snapshot work.Snapshot
			if !r.OK || json.Unmarshal(r.Data, &snapshot) != nil || snapshot.Version != before.Version+1 || len(snapshot.Tickets) != 3 {
				t.Fatal("expected a single committed mutation", raw, r.Error, snapshot.Version)
			}
		}
		return req
	}
	desktop(`{"op":"setProperty","property":"project","ticketId":"LOL-2","rev":1,"text":"donso","request":"project"}`)
	desktop(`{"op":"setProperty","property":"priority","ticketId":"LOL-2","rev":2,"ticket":{"priority":2,"state":"done","limit":16,"delivery":"merge"},"request":"priority"}`)
	desktop(`{"op":"setProperty","property":"agent","ticketId":"LOL-1","rev":1,"text":"opencode","request":"agent"}`)
	pass := func() { d.workPass(t.Context()); d.wg.Wait() }
	pass()
	before := d.workStore.View()
	second := before.Ticket("LOL-2")
	if second.Priority != 2 || second.State != "draft" || second.Limit != 4 || second.Delivery != "" ||
		len(before.Grants)+len(before.Attempts)+len(nat.manualAgentCalls()) != 0 {
		t.Fatal("inline edits gave execution rights or overwrote unrelated fields", second)
	}
	selection := func(rev int) string {
		return fmt.Sprintf(`{"op":"startTickets","managerId":"manager-1","rev":1,"tickets":[{"id":"LOL-1","rev":2},{"id":"LOL-2","rev":%d}],"request":"start"}`, rev)
	}
	if d.handle(t.Context(), protocol.Request{Cmd: "workChange", Args: json.RawMessage(selection(second.Rev - 1))}).OK || d.workStore.View() != before {
		t.Fatal("stale second ticket partially authorized the first")
	}
	req := desktop(selection(second.Rev))
	queued := d.workStore.View()
	if len(queued.Grants) != 2 || queued.Grants["LOL-1"].ID != "nori" || queued.Grants["LOL-2"].ID != "donso" || len(nat.manualAgentCalls()) != 0 {
		t.Fatal("RPC must queue the selected repositories for the normal worker pass", queued.Grants)
	}
	pass()
	started := d.workStore.View()
	if len(started.Attempts) != 2 || started.Attempts[0].Ticket != "LOL-2" || started.Attempts[0].Agent != "codex" ||
		started.Attempts[1].Ticket != "LOL-1" || started.Attempts[1].Agent != "opencode" {
		t.Fatal("worker pass ignored edited priority or worker choice", started.Attempts)
	}
	if r := d.handle(t.Context(), req); !r.OK || d.workStore.View() != started {
		t.Fatal("retry after launch reauthorized work", r.Error)
	}
	pass()
	after := d.workStore.View()
	calls := nat.manualAgentCalls()
	if len(calls) != 2 || len(after.Attempts) != 2 || len(after.Grants) != 0 || after.Ticket("LOL-3").State != "draft" || len(tracker.CallNames()) != 0 {
		t.Fatal("unexpected launch, retained authorization, or tracker access", calls, after.Grants, tracker.CallNames())
	}
	for _, call := range calls {
		id := map[string]string{"nori": "LOL-1", "donso": "LOL-2"}[call.project]
		v := after.Ticket(id)
		if v == nil || len(v.Sessions) != 1 || v.Sessions[0] != call.id || !strings.Contains(call.prompt, id) ||
			!strings.Contains(call.prompt, v.Brief) || !strings.Contains(call.prompt, v.Criteria) {
			t.Fatal("worker did not receive the stored ticket on the selected project", call)
		}
	}
}

func TestWorkStartTicketsRechecksProjectSettings(t *testing.T) {
	d, nat, apply := workFixture(t)
	var refs []work.TicketRef
	for _, project := range []string{"nori", "donso"} {
		v := fixtureTicket()
		v.Projects, v.Agent = []string{project}, ""
		x := apply(work.Change{Op: "ticket", Ticket: v})
		added := x.Tickets[len(x.Tickets)-1]
		refs = append(refs, work.TicketRef{ID: added.ID, Rev: added.Rev})
	}
	apply(work.Change{Op: "startTickets", ManagerID: "manager-1", Rev: 1, Tickets: refs})
	// Cosmetic changes are harmless. A changed launch environment must
	// invalidate only its own grant, even when both were approved together.
	d.cfg.ProjectByName("nori").Label = "Backend"
	d.cfg.ProjectByName("donso").Env = map[string]string{"MODE": "different"}
	d.workPass(t.Context())
	d.wg.Wait()
	x := d.workStore.View()
	calls := nat.manualAgentCalls()
	held := x.Ticket("LOL-2")
	if len(calls) != 1 || calls[0].project != "nori" || len(x.Attempts) != 1 || x.Attempts[0].Agent != d.cfg.AgentForProject("nori") ||
		held.State != "ready" || !strings.Contains(held.Reason, "Project changed") || len(held.Sessions) != 0 {
		t.Fatal("worker pass did not revalidate each ticket's launch settings", calls, held)
	}
}
