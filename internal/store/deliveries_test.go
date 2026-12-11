package store_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// deliveryTask is the Vikunja task the delivery tests' runs answer.
const deliveryTask = 7

// inboundRun is a run seedInbound records.
type inboundRun struct {
	name, family, state, submit string
	// message is the owner's message its request carries ("" for none:
	// no comment, no transcript entry).
	message string
	// gordonMessage keys the run's identity by a Gordon message's id
	// instead of a comment's, with or without a transcript entry.
	gordonMessage bool
	task          int64
}

// seedInbound records r on a new inbox row with the profile prof, its
// request keyed req/<name>, and, with a message, a comment follow-up's
// identity and the owner's transcript entry keyed by that request (a
// Gordon message's identity instead with gordonMessage). It returns the
// inbox row's id.
func seedInbound(t *testing.T, dbURL string, r inboundRun, prof profile.Resolved) int64 {
	t.Helper()
	if r.task == 0 {
		r.task = deliveryTask
	}
	inbox := seedInboxRow(t, dbURL, "seed/"+r.name)
	comment, message := int64(0), int64(0)
	switch {
	case r.gordonMessage:
		message = inbox
	case r.message != "":
		comment = inbox
	}
	if r.message != "" {
		storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, author, ref, body, key)
			VALUES ($1, 'vikunja', 'owner_message', 'owner', $2, $3, $4)`,
			r.task, "https://v/tasks/7#comment-"+r.name, r.message, "req/"+r.name)
	}
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, request_key, inbox_id, identity, profile, state)
		VALUES ($1, $2, $3, $4, jsonb_build_object('task_id', $5::bigint, 'variant', 'claude-opus',
			'comment_id', $6::bigint, 'message_id', $9::bigint), $7, $8)`,
		r.name, r.family, "req/"+r.name, inbox, r.task, comment, prof, r.state, message)
	if r.submit != "" {
		a := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, r.name), "")
		storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family, state)
			VALUES ($1, $2, $3, $4, $5, $6)`, inbox, a.Key, string(a.Kind), string(a.Target), r.family, r.submit)
	}
	return inbox
}

// seedInboxRow records an inbox row keyed key and returns its id.
func seedInboxRow(t *testing.T, dbURL, key string) int64 {
	t.Helper()
	var inbox int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, scope, headers, body)
		VALUES ('vikunja', $1, 'task.comment.created', 'vikunja/project/3', '{}', '{}') RETURNING id`,
		[]any{key}, &inbox)
	return inbox
}

var doProfile = profile.Resolved{Variant: "claude-opus", Mode: profile.ModeImplement, Profile: "kelos-do",
	ServiceAccount: "agent", Capabilities: []profile.Capability{profile.GitHubWrite}}

func TestTaskInboundReadsTheLiveRunAndTheRunsWaiting(t *testing.T) {
	s, dbURL := storetest.Open(t)
	impl := seedInbound(t, dbURL, inboundRun{name: "impl", family: "vikunja-implement", state: "active",
		submit: store.ActionDone}, doProfile)
	followUp := doProfile
	followUp.Mode = profile.ModeFollowUp
	// Runs stored under the families' current names and under their
	// legacy vikunja-* ones (before the rename) both wait, read under the
	// current name.
	fu := seedInbound(t, dbURL, inboundRun{name: "fu", family: "task-followup", state: "submitting",
		submit: store.ActionPending, message: "<p>also fix the docs</p>"}, followUp)
	wake := seedInbound(t, dbURL, inboundRun{name: "wake", family: "task-wake", state: "submitting",
		submit: store.ActionPending}, followUp)
	unread := seedInbound(t, dbURL, inboundRun{name: "unread", family: "vikunja-followup", state: "submitting",
		submit: store.ActionPending, gordonMessage: true}, followUp)
	asked := seedInbound(t, dbURL, inboundRun{name: "asked", family: "vikunja-followup", state: "submitting",
		submit: store.ActionPending, gordonMessage: true, message: "and the tests"}, followUp)
	seedInbound(t, dbURL, inboundRun{name: "done", family: "vikunja-followup", state: "finished",
		message: "old"}, followUp)
	seedInbound(t, dbURL, inboundRun{name: "other", family: "vikunja-followup", state: "submitting",
		submit: store.ActionPending, message: "elsewhere", task: deliveryTask + 1}, followUp)
	seedInbound(t, dbURL, inboundRun{name: "review", family: "pr-review", state: "submitting",
		submit: store.ActionPending}, followUp)

	live, waiting, err := s.TaskInbound(ctx, deliveryTask, "impl", impl)
	if err != nil {
		t.Fatal(err)
	}
	if want := (store.LiveRun{Name: "impl", InboxID: impl, TaskID: deliveryTask, Profile: doProfile}); !reflect.DeepEqual(live, want) {
		t.Fatalf("live = %+v\nwant %+v", live, want)
	}
	want := []store.Waiting{
		{Name: "fu", InboxID: fu, Family: run.TaskFollowUp, Variant: "claude-opus", Profile: followUp,
			State: store.RunSubmitting, Queued: true, FollowUp: true, Found: true, Source: store.SourceVikunja,
			Ref: "https://v/tasks/7#comment-fu", Body: "<p>also fix the docs</p>"},
		{Name: "wake", InboxID: wake, Family: run.TaskWake, Variant: "claude-opus", Profile: followUp,
			State: store.RunSubmitting, Queued: true},
		{Name: "unread", InboxID: unread, Family: run.TaskFollowUp, Variant: "claude-opus", Profile: followUp,
			State: store.RunSubmitting, Queued: true, FollowUp: true},
		{Name: "asked", InboxID: asked, Family: run.TaskFollowUp, Variant: "claude-opus", Profile: followUp,
			State: store.RunSubmitting, Queued: true, FollowUp: true, Found: true, Source: store.SourceVikunja,
			Ref: "https://v/tasks/7#comment-asked", Body: "and the tests"},
	}
	if !reflect.DeepEqual(waiting, want) {
		t.Fatalf("waiting = %+v\nwant %+v", waiting, want)
	}
}

func TestTaskInboundRefusesARunThatIsNotLive(t *testing.T) {
	s, dbURL := storetest.Open(t)
	older := seedInbound(t, dbURL, inboundRun{name: "impl", family: "vikunja-implement", state: "active"}, doProfile)
	// impl runs again: its current generation is a later inbox row.
	active := seedInboxRow(t, dbURL, "seed/impl-again")
	storetest.Exec(t, dbURL, `UPDATE runs SET inbox_id = $1 WHERE name = 'impl'`, active)
	queued := seedInbound(t, dbURL, inboundRun{name: "fu", family: "vikunja-followup", state: "submitting"}, doProfile)
	done := seedInbound(t, dbURL, inboundRun{name: "done", family: "vikunja-followup", state: "finished"}, doProfile)
	review := seedInbound(t, dbURL, inboundRun{name: "review", family: "pr-review", state: "active"}, doProfile)
	for _, c := range []struct {
		name  string
		task  int64
		run   string
		inbox int64
	}{
		{"another task's run", deliveryTask + 1, "impl", active},
		{"an older generation", deliveryTask, "impl", older},
		{"an unknown run", deliveryTask, "nobody", active},
		{"a run still submitting", deliveryTask, "fu", queued},
		{"a finished run", deliveryTask, "done", done},
		{"a run answering no task", deliveryTask, "review", review},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := s.TaskInbound(ctx, c.task, c.run, c.inbox)
			if !errors.Is(err, store.ErrNotLiveRun) {
				t.Fatalf("err = %v, want ErrNotLiveRun", err)
			}
		})
	}
}

func TestDeliverMessagesFinishesTheQueuedRunsAndRecordsThem(t *testing.T) {
	s, dbURL := storetest.Open(t)
	impl := seedInbound(t, dbURL, inboundRun{name: "impl", family: "vikunja-implement", state: "active"}, doProfile)
	first := seedInbound(t, dbURL, inboundRun{name: "fu1", family: "vikunja-followup", state: "submitting",
		submit: store.ActionPending, message: "first"}, doProfile)
	second := seedInbound(t, dbURL, inboundRun{name: "fu2", family: "vikunja-followup", state: "submitting",
		submit: store.ActionAmbiguous, message: "second"}, doProfile)
	live, waiting, err := s.TaskInbound(ctx, deliveryTask, "impl", impl)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeliverMessages(ctx, live, waiting); err != nil {
		t.Fatal(err)
	}
	// Delivering again (a pod asking twice) records nothing more, even
	// past the state guard.
	if err := s.DeliverMessages(ctx, live, waiting); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE runs SET state = 'submitting' WHERE name IN ('fu1', 'fu2')`)
	if err := s.DeliverMessages(ctx, live, waiting); err != nil {
		t.Fatal(err)
	}
	var deliveries, entries int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM run_deliveries`, nil, &deliveries)
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE detail = 'delivered'`, nil, &entries)
	if deliveries != 2 || entries != 2 {
		t.Fatalf("%d deliveries and %d delivered entries, want two of each", deliveries, entries)
	}
	for _, r := range []struct {
		name  string
		inbox int64
	}{{"fu1", first}, {"fu2", second}} {
		var state, phase, submit string
		storetest.QueryRow(t, dbURL, `SELECT r.state, r.phase, a.state FROM runs r JOIN actions a ON a.inbox_id = r.inbox_id
			WHERE r.name = $1`, []any{r.name}, &state, &phase, &submit)
		if state != store.RunFinished || phase != store.PhaseCancelled || submit != store.ActionDone {
			t.Errorf("%s: state %q phase %q submission %q, want finished, cancelled, done", r.name, state, phase, submit)
		}
		var author, body string
		storetest.QueryRow(t, dbURL, `SELECT author, body FROM transcript_entries
			WHERE vikunja_id = $1 AND kind = 'run_event' AND detail = 'delivered' AND ref = $2`,
			[]any{deliveryTask, r.name}, &author, &body)
		if author != "claude-opus" || body != "impl" {
			t.Errorf("%s: delivered entry by %q naming %q, want claude-opus naming impl", r.name, author, body)
		}
	}
	got, err := s.Deliveries(ctx, "impl", impl, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("deliveries = %+v, want two", got)
	}
	for i, want := range []struct{ run, body string }{{"fu1", "first"}, {"fu2", "second"}} {
		d := got[i]
		if d.QueuedRun != want.run || d.Body != want.body || d.Source != store.SourceVikunja ||
			d.Ref != "https://v/tasks/7#comment-"+want.run || d.DeliveredAt.IsZero() {
			t.Errorf("delivery %d = %+v, want %s's %q", i, d, want.run, want.body)
		}
	}
	after, err := s.Deliveries(ctx, "impl", impl, got[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 1 || after[0].ID != got[1].ID {
		t.Fatalf("deliveries after %d = %+v, want only %d", got[0].ID, after, got[1].ID)
	}
	if other, err := s.Deliveries(ctx, "impl", impl+1000, 0); err != nil || len(other) != 0 {
		t.Fatalf("another generation's deliveries = %+v, %v; want none", other, err)
	}
}

func TestDeliverMessagesSkipsARunNoLongerSubmitting(t *testing.T) {
	s, dbURL := storetest.Open(t)
	impl := seedInbound(t, dbURL, inboundRun{name: "impl", family: "vikunja-implement", state: "active"}, doProfile)
	seedInbound(t, dbURL, inboundRun{name: "fu", family: "vikunja-followup", state: "submitting",
		submit: store.ActionPending, message: "taken back"}, doProfile)
	live, waiting, err := s.TaskInbound(ctx, deliveryTask, "impl", impl)
	if err != nil {
		t.Fatal(err)
	}
	// Retracted between the read and the delivery.
	if _, err := s.CancelRuns(ctx, []string{"fu"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeliverMessages(ctx, live, waiting); err != nil {
		t.Fatal(err)
	}
	got, err := s.Deliveries(ctx, "impl", impl, 0)
	if err != nil || len(got) != 0 {
		t.Fatalf("deliveries = %+v, %v; want none", got, err)
	}
	var entries int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE detail = 'delivered'`, nil, &entries)
	if entries != 0 {
		t.Fatalf("%d delivered entries, want none", entries)
	}
}

func TestDeliveriesAnswerAtMostMaxDeliveries(t *testing.T) {
	s, dbURL := storetest.Open(t)
	for i := range store.MaxDeliveries + 1 {
		storetest.Exec(t, dbURL, `INSERT INTO run_deliveries (run_name, inbox_id, vikunja_id, queued_run, queued_inbox,
			source, body) VALUES ('impl', 1, 7, 'fu', $1, 'gordon', 'm')`, i+1)
	}
	got, err := s.Deliveries(ctx, "impl", 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != store.MaxDeliveries {
		t.Fatalf("%d deliveries, want %d", len(got), store.MaxDeliveries)
	}
}
