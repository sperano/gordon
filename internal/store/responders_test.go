package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// seedResponder records a run of family for Vikunja task task on a new
// inbox row, in state, with its submission in submit ("" for none); it
// returns the inbox row's id.
func seedResponder(t *testing.T, dbURL, name, family string, task int64, state, submit string) int64 {
	t.Helper()
	var inbox int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, kind, scope, headers, body)
		VALUES ('vikunja', $1, 'task.comment.created', 'vikunja/project/3', '{}', '{}') RETURNING id`,
		[]any{"seed/" + name}, &inbox)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, inbox_id, identity, profile, state)
		VALUES ($1, $2, $3, jsonb_build_object('task_id', $4::bigint), '{}', $5)`, name, family, inbox, task, state)
	if submit != "" {
		a := action.New(action.SubmitTask, action.KelosTask(route.KelosNamespace, name), "")
		storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family, state)
			VALUES ($1, $2, $3, $4, $5, $6)`, inbox, a.Key, string(a.Kind), string(a.Target), family, submit)
	}
	return inbox
}

func TestTaskResponders(t *testing.T) {
	s, dbURL := storetest.Open(t)
	impl := seedResponder(t, dbURL, "impl", "vikunja-implement", 5, "active", store.ActionDone)
	pending := seedResponder(t, dbURL, "fu-pending", "vikunja-followup", 5, "submitting", store.ActionPending)
	seedResponder(t, dbURL, "self", "vikunja-followup-answer", 5, "submitting", store.ActionPending)
	running := seedResponder(t, dbURL, "fu-running", "vikunja-followup-discuss", 5, "submitting", store.ActionRunning)
	ambiguous := seedResponder(t, dbURL, "fu-ambiguous", "vikunja-followup", 5, "submitting", store.ActionAmbiguous)
	dead := seedResponder(t, dbURL, "fu-dead", "vikunja-followup", 5, "submitting", store.ActionFailed)
	seedResponder(t, dbURL, "fu-done", "vikunja-followup", 5, "finished", store.ActionDone)
	cancelled := seedResponder(t, dbURL, "fu-cancelled", "vikunja-followup", 5, "finished", store.ActionDone)
	storetest.Exec(t, dbURL, `UPDATE runs SET task_exists = true WHERE name = 'fu-cancelled'`)
	seedResponder(t, dbURL, "review", "pr-review", 5, "active", store.ActionDone)
	seedResponder(t, dbURL, "other-task", "vikunja-followup", 55, "submitting", store.ActionPending)
	got, err := s.TaskResponders(ctx, 5, "self")
	if err != nil {
		t.Fatal(err)
	}
	want := []store.Responder{{Name: "impl", InboxID: impl}, {Name: "fu-pending", InboxID: pending, Queued: true},
		{Name: "fu-running", InboxID: running, Queued: true}, {Name: "fu-ambiguous", InboxID: ambiguous, Queued: true},
		{Name: "fu-dead", InboxID: dead}, {Name: "fu-cancelled", InboxID: cancelled, Finished: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TaskResponders = %+v\nwant %+v", got, want)
	}
}
