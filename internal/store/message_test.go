package store_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store/storetest"
)

// messageRun is the follow-up of Gordon-owned message id on task 5.
func messageRun(id int64) route.Decision {
	ident := run.Identity{Family: run.TaskFollowUp, Project: "gordon", TaskID: 5, GordonTaskID: 5, MessageID: id}
	name := ident.Name()
	return route.Decision{Outcome: route.Dispatch, DeliveryKey: "k", RequestKey: "command/task/5/web-k",
		Families: []route.FamilyDecision{{Family: run.TaskFollowUp, Project: "gordon", Outcome: route.Dispatch,
			Runs:    []route.Run{{Name: name, Identity: ident, Profile: profile.Resolved{ConfigVersion: "v1"}}},
			Actions: []action.Action{action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, name), "")},
		}}}
}

// TestMessageRunIsReadByItsMessage: the run of a Gordon-owned message is
// read back with the message's id and no comment, by the ledger (which a
// retract matches) and by the submitter (whose hold is retractable).
func TestMessageRunIsReadByItsMessage(t *testing.T) {
	s, _ := storetest.Open(t)
	dec := messageRun(42)
	name := dec.Families[0].Runs[0].Name
	if name != "grdn-5-gordon-followup-msg42" {
		t.Fatalf("run named %q", name)
	}
	recorded(t, s, "k1", dec.RequestKey, dec)
	led := s.Ledger(ctx)
	got := led.TaskRuns(5, []run.Family{run.TaskFollowUp})
	if led.Err != nil || len(got) != 1 || got[0].Name != name || got[0].Message != 42 || got[0].Comment != 0 {
		t.Fatalf("TaskRuns = %+v (%v), want the run of message 42", got, led.Err)
	}
	r, err := s.RunToSubmit(ctx, name)
	if err != nil || r.MessageID != 42 || r.CommentID != 0 || r.TaskID != 5 {
		t.Fatalf("RunToSubmit = %+v, %v; want message 42 and no comment", r, err)
	}
}

// TestWebDoIsOneMessagePerKey: the web role stores a do once per key; the
// claimed row's id is the message's, the same however often it is sent.
func TestWebDoIsOneMessagePerKey(t *testing.T) {
	owner, web, dbURL := webStore(t)
	do := webCommand(event.CommandDo, "m1")
	do.Text = "wrap the call"
	if _, dup, err := web.AcceptWebCommand(ctx, do, 0); err != nil || dup {
		t.Fatalf("first do: duplicate %v, %v", dup, err)
	}
	again := do
	again.Text = "something else"
	if _, dup, err := web.AcceptWebCommand(ctx, again, 0); err != nil || !dup {
		t.Fatalf("the key again: duplicate %v, %v; want a duplicate", dup, err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key = $1`, do.DeliveryKey()); n != 1 {
		t.Fatalf("%d rows for the message, want 1", n)
	}
	it := claimOne(t, owner, "w")
	ev, err := event.Parse(it.Delivery())
	if err != nil || ev.InboxID != it.ID || it.ID <= 0 || ev.Command.Name != event.CommandDo || ev.Command.Text != "wrap the call" {
		t.Fatalf("claimed %+v (%v), want the first do with its row id %d", ev, err, it.ID)
	}
	var stored event.Command
	if err := json.Unmarshal(it.Body, &stored); err != nil || stored.Message != 0 {
		t.Fatalf("stored command %+v (%v): the id is the row's, never the body's", stored, err)
	}
}

// TestWebRoleRetractsAMessage: a retract naming a Gordon message passes
// the web role's insert check as one naming a comment does.
func TestWebRoleRetractsAMessage(t *testing.T) {
	_, web, _ := webStore(t)
	c := webCommand(event.CommandRetract, "r1")
	c.Message = 42
	if key, dup, err := web.AcceptWebCommand(ctx, c, 0); err != nil || dup || key != c.DeliveryKey() {
		t.Fatalf("AcceptWebCommand = %q, %v, %v", key, dup, err)
	}
}
