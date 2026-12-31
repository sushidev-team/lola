package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sushidev-team/lola/internal/linear"
	"github.com/sushidev-team/lola/internal/protocol"
	"github.com/sushidev-team/lola/internal/work"
)

func TestWorkAcceptProposalsDesktopOnly(t *testing.T) {
	d, nat, apply := workFixture(t)
	tracker := &linear.Fake{}
	d.lin = tracker
	d.planSummarize = func(context.Context, string, string) (string, error) {
		return `{"summary":"Updates","proposals":[
			{"project":"nori","title":"Update A","brief":"Upgrade A","criteria":"Build passes","evidence":"Source A"},
			{"project":"donso","title":"Update B","brief":"Upgrade B","criteria":"Tests pass","evidence":"Source B"}
		]}`, nil
	}
	apply(work.Change{Op: "propose", ManagerID: "manager-1", Text: "Suggest updates"})
	d.workPass(t.Context())
	d.wg.Wait()
	x := d.workStore.View()
	if len(x.Proposals) != 2 {
		t.Fatal("expected two proposals", x.Events)
	}
	p := x.Proposals
	raw := fmt.Sprintf(`{"op":"acceptProposals","managerId":"manager-1","rev":%d,"replyId":%d,"proposalIds":[%d,%d],"request":"batch"}`, x.Managers[0].Rev, p[0].ReplyID, p[0].ID, p[1].ID)
	req := protocol.Request{Cmd: "workChange", Args: json.RawMessage(raw)}
	if d.handleRemote(t.Context(), req).OK {
		t.Fatal("accepted remote mutation")
	}
	d.workReadOnly = true
	if d.handle(t.Context(), req).OK || d.workStore.View() != x {
		t.Fatal("accepted read-only mutation")
	}
	d.workReadOnly = false
	for range 2 {
		resp := d.handle(t.Context(), req)
		var got work.Snapshot
		if !resp.OK || json.Unmarshal(resp.Data, &got) != nil || got.Version != x.Version+1 || len(got.Tickets) != 2 || len(got.Proposals) != 0 {
			t.Fatal("expected the same committed batch on retry", resp.Error, got)
		}
	}
	d.workPass(t.Context())
	d.wg.Wait()
	after := d.workStore.View()
	if after.Tickets[0].State != "draft" || after.Tickets[1].State != "draft" || len(after.Grants)+len(after.Attempts)+len(after.Queue)+len(nat.manualAgentCalls())+len(tracker.CallNames()) != 0 {
		t.Fatal("batch acceptance must create only local drafts")
	}
}
