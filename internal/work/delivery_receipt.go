package work

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

func (d Delivery) SameGrant(other Delivery) bool {
	return d.Ticket == other.Ticket && d.Manager == other.Manager && d.Report == other.Report &&
		d.Rule == other.Rule && slices.Equal(d.Files, other.Files) &&
		d.Mode == other.Mode && d.Rev == other.Rev && d.Project == other.Project &&
		slices.Equal(d.Alerts, other.Alerts) && slices.Equal(d.Manifests, other.Manifests)
}

// DeliveryFinished distinguishes a confirmed remote merge from an acceptance
// of the current checkout. Cleanup can remove that checkout immediately.
func (x *Image) DeliveryFinished(t *Ticket) bool {
	return t.State == "done" && strings.HasPrefix(x.Accepted[t.ID], "merged:")
}

// AwaitingDelivery identifies tickets needing reconciliation or a warning.
// The stored record alone cannot grant authority to merge or close a ticket.
func (x *Image) AwaitingDelivery(session string) (Delivery, bool) {
	for _, t := range x.Tickets {
		if (t.State == "running" || t.State == "blocked") && len(t.Sessions) == 1 && t.Sessions[0] == session {
			d := x.Deliveries[t.ID]
			return d, Publishes(d.Mode)
		}
	}
	return Delivery{}, false
}

func (x *Image) clearDeliveryState(session string) {
	delete(x.Observed, "merge:"+session)
	delete(x.Observed, "delivery:"+session)
	delete(x.Observed, "deliveryHead:"+session)
}

// Work observation also sees generic agent transitions. Keep the specific
// PR decision visible until the head changes or a person takes over.
func (x *Image) deliveryReason(s Session) string {
	head, _, _ := strings.Cut(s.Head, ":")
	if want := x.Observed["deliveryHead:"+s.ID]; want != "" && want != head && !(head == "" && s.PR != "") {
		return ""
	}
	return x.Observed["delivery:"+s.ID]
}

func (x *Image) DeliveryNotice(d Delivery, session, head, reason string, now time.Time) error {
	if live, ok := x.DeliveryFor(session, d.Project); !ok || !live.SameGrant(d) || !Publishes(d.Mode) {
		return stale
	}
	t := x.Ticket(d.Ticket)
	if x.HasDeliveryNotice(d, session, head, reason) {
		return Unchanged
	}
	t.Reason = reason
	x.Observed["deliveryHead:"+session] = head
	x.Touch(t, now)
	key := "delivery:" + session
	if x.Observed[key] != reason {
		x.Observed[key] = reason
		x.Add(now, t.Manager, t.ID, "delivery", reason, session)
	}
	return nil
}

func (x *Image) HasDeliveryNotice(d Delivery, session, head, reason string) bool {
	t := x.Ticket(d.Ticket)
	return t != nil && t.Reason == reason && x.Observed["deliveryHead:"+session] == head
}

// A submitted merge may have been queued by GitHub even if the response
// was lost. Keep the reservation through restart until GitHub confirms it.
func (x *Image) PendingMerge(session string) string {
	return x.Observed["merge:"+session]
}

func (x *Image) ReserveMerge(d Delivery, session string, number int, head string, now time.Time) error {
	if d.Mode != "merge" || number <= 0 || head == "" || x.PendingMerge(session) != "" {
		return stale
	}
	reason := fmt.Sprintf("PR #%d · Merge requested. Waiting for GitHub confirmation.", number)
	if err := x.DeliveryNotice(d, session, head, reason, now); err != nil {
		return err
	}
	x.Observed["merge:"+session] = fmt.Sprintf("%d:%s", number, head)
	return nil
}

// ConfirmDelivery accepts a human merge in PR mode, too. Never close a
// ticket on the strength of the merge request or the worker's own report.
func (x *Image) ConfirmDelivery(d Delivery, session string, number int, head string, now time.Time) error {
	if live, ok := x.DeliveryReceiptFor(session, d.Project); !ok || !live.SameGrant(d) || !Publishes(d.Mode) || number <= 0 || head == "" {
		return stale
	}
	if pending := x.PendingMerge(session); pending != "" && pending != fmt.Sprintf("%d:%s", number, head) {
		return stale
	}
	t := x.Ticket(d.Ticket)
	t.State, t.Reason = "done", ""
	t.Evidence = fmt.Sprintf("GitHub confirmed PR #%d merged · %s", number, head)
	x.Accepted[t.ID] = "merged:" + head
	x.clearDeliveryState(session)
	x.Touch(t, now)
	x.Add(now, t.Manager, t.ID, "decision", t.Evidence, session)
	return nil
}
