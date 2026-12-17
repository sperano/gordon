package store_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// gordonNamesMigration is the v1 migration that renames the vikunja-*
// families and the task updates' vikunja source.
const gordonNamesMigration = "202612170134_gordon_names.sql"

// oldTaskUpdateBody is a task update a previous release queued; its
// delivery key's digest is its data's (event.ParseTaskUpdate).
const oldTaskUpdateBody = `{"event_name":"task.updated","data":{"task":{"id":7,"project_id":3},` +
	`"gordon":{"requeue":"k","depth":1}}}`

// TestGordonNamesMigration: the families stored under a vikunja-* name
// (runs' column and identity, actions, run completions) take their task-*
// name, others are untouched; a task update still waiting moves to the
// task source with the keys the router now gives it, and a finished one
// or a Vikunja webhook's row keeps what it recorded.
func TestGordonNamesMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateBefore(ctx, gordonNamesMigration); err != nil {
		t.Fatal(err)
	}
	parsed, err := event.ParseTaskUpdate([]byte(oldTaskUpdateBody))
	if err != nil {
		t.Fatal(err)
	}
	oldKey := "vikunja/task.updated/7/" + parsed.DeliveryKey[len("task/updated/7/"):]
	pending := seedOldInbox(t, dbURL, oldKey, "vikunja/task.updated", "pending")
	failed := seedOldInbox(t, dbURL, oldKey+"-failed", "vikunja/task.updated", "failed")
	done := seedOldInbox(t, dbURL, "vikunja/task.updated/7/done", "vikunja/task.updated", "done")
	comment := seedOldInbox(t, dbURL, "vikunja/comment/9", "vikunja/task.comment.created", "pending")
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, inbox_id, identity, profile) VALUES
		('impl', 'vikunja-implement', $1, '{"family":"vikunja-implement","task_id":7}', '{}'),
		('review', 'pr-review', $1, '{"family":"pr-review","pr":3}', '{}')`, done)
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family) VALUES
		($1, 'chain', 'post-notice', 'vikunja/task/7', 'vikunja-chain'),
		($1, 'projection', 'project-status', 'vikunja/task/7', 'vikunja-projection'),
		($1, 'ready', 'notify', 'vikunja/task/7', 'pr-readiness')`, done)
	storetest.Exec(t, dbURL, `INSERT INTO run_completions (name, inbox_id, family, phase) VALUES
		('impl', $1, 'vikunja-followup', 'Succeeded')`, done)

	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{"impl": "task-implement|task-implement", "review": "pr-review|pr-review"} {
		var got string
		storetest.QueryRow(t, dbURL, `SELECT family || '|' || (identity->>'family') FROM runs WHERE name = $1`,
			[]any{name}, &got)
		if got != want {
			t.Errorf("run %s family|identity = %q, want %q", name, got, want)
		}
	}
	for key, want := range map[string]string{"chain": "task-chain", "projection": "task-projection", "ready": "pr-readiness"} {
		var got string
		storetest.QueryRow(t, dbURL, `SELECT family FROM actions WHERE key = $1`, []any{key}, &got)
		if got != want {
			t.Errorf("action %s family = %q, want %q", key, got, want)
		}
	}
	var completion string
	storetest.QueryRow(t, dbURL, `SELECT family FROM run_completions WHERE name = 'impl'`, nil, &completion)
	if completion != "task-followup" {
		t.Errorf("run completion family = %q, want task-followup", completion)
	}

	wantPending := inboxRow{string(event.SourceTask), parsed.DeliveryKey, "task/7", string(event.TaskUpdated), "task/project/3"}
	for id, want := range map[int64]inboxRow{
		pending: wantPending,
		failed: {string(event.SourceTask), parsed.DeliveryKey + "-failed", "task/7", string(event.TaskUpdated),
			"task/project/3"},
		done:    {"vikunja", "vikunja/task.updated/7/done", "vikunja/task/7", "vikunja/task.updated", "vikunja/project/3"},
		comment: {"vikunja", "vikunja/comment/9", "vikunja/task/7", "vikunja/task.comment.created", "vikunja/project/3"},
	} {
		if got := readInboxRow(t, dbURL, id); got != want {
			t.Errorf("inbox row %d = %+v, want %+v", id, got, want)
		}
	}
	// The new worker parses the moved row's body under the key it now has.
	var source, body string
	storetest.QueryRow(t, dbURL, `SELECT source, convert_from(body, 'UTF8') FROM inbox WHERE id = $1`,
		[]any{pending}, &source, &body)
	ev, err := event.Parse(event.Delivery{Source: event.Source(source), Body: []byte(body)})
	if err != nil || ev.DeliveryKey != wantPending.deliveryKey || ev.RequestKey != wantPending.requestKey ||
		ev.Scope() != wantPending.scope {
		t.Fatalf("moved row parses as %+v, %v; want its stored keys %+v", ev, err, wantPending)
	}
}

// inboxRow is what the migration may rewrite of an inbox row.
type inboxRow struct{ source, deliveryKey, requestKey, kind, scope string }

// seedOldInbox stores a row a previous release queued: a task update of
// task 7 in project 3 under the vikunja source.
func seedOldInbox(t *testing.T, dbURL, key, kind, state string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body, state)
		VALUES ('vikunja', $1, 'vikunja/task/7', $2, 'vikunja/project/3', '{}', convert_to($3, 'UTF8'), $4)
		RETURNING id`, []any{key, kind, oldTaskUpdateBody, state}, &id)
	return id
}

func readInboxRow(t *testing.T, dbURL string, id int64) inboxRow {
	t.Helper()
	var r inboxRow
	storetest.QueryRow(t, dbURL, `SELECT source, delivery_key, request_key, kind, scope FROM inbox WHERE id = $1`,
		[]any{id}, &r.source, &r.deliveryKey, &r.requestKey, &r.kind, &r.scope)
	return r
}
