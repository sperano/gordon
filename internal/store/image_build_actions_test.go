package store_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func buildCreate(id string, attempt int) action.Action {
	return action.BuildTask(action.CreateBuildTask, "kelos-agents", "img-app-"+id, id, attempt)
}

// TestQueueImageBuildActions: the actions hang on the migration's inbox
// row, which stays done, with the image build family; a key queued twice
// is one action, and a deletion keeps the creation it waits for.
func TestQueueImageBuildActions(t *testing.T) {
	s, dbURL := storetest.Open(t)
	create := buildCreate("m1", 1)
	del := action.BuildTask(action.DeleteBuildTask, "kelos-agents", "img-app-m1", "m1", 1).WaitFor(create)
	if err := s.QueueImageBuildActions(ctx, create); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueImageBuildActions(ctx, create, del); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM actions a JOIN inbox i ON i.id = a.inbox_id
		WHERE i.delivery_key = $1 AND i.state = 'done' AND i.source = 'gordon' AND a.family = $2 AND a.project = ''`,
		store.ImageBuildInbox, store.ImageBuildFamily); n != 2 {
		t.Fatalf("%d image build actions, want 2", n)
	}
	var after, kind, target, value, detail string
	storetest.QueryRow(t, dbURL, `SELECT after_key, kind, target, value, detail FROM actions WHERE key = $1`,
		[]any{del.Key}, &after, &kind, &target, &value, &detail)
	if after != create.Key || kind != string(action.DeleteBuildTask) || target != "kelos/kelos-agents/img-app-m1" ||
		value != "m1" || detail != "1" {
		t.Fatalf("deletion = %s %s %s %s after %q", kind, target, value, detail, after)
	}
}

// TestQueueImageBuildActionsWithoutTheInboxRow: a database missing the
// row refuses, queueing nothing.
func TestQueueImageBuildActionsWithoutTheInboxRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	storetest.Exec(t, dbURL, `DELETE FROM inbox WHERE delivery_key = $1`, store.ImageBuildInbox)
	if err := s.QueueImageBuildActions(ctx, buildCreate("m1", 1)); !errors.Is(err, store.ErrNoImageBuildInbox) {
		t.Fatalf("QueueImageBuildActions = %v, want ErrNoImageBuildInbox", err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM actions`); n != 0 {
		t.Fatalf("%d actions queued", n)
	}
}

// TestImageBuildActionStates reads each queued key's state, a cancelled
// one as such, and leaves out keys never queued and other inbox rows'
// actions of the same key.
func TestImageBuildActionStates(t *testing.T) {
	s, dbURL := storetest.Open(t)
	keys := map[string]action.Action{}
	for _, id := range []string{"pending", "done", "cancelled", "failed"} {
		keys[id] = buildCreate(id, 1)
		if err := s.QueueImageBuildActions(ctx, keys[id]); err != nil {
			t.Fatal(err)
		}
	}
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'done' WHERE key = $1`, keys["done"].Key)
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'done', last_error = 'cancelled: build gone' WHERE key = $1`,
		keys["cancelled"].Key)
	storetest.Exec(t, dbURL, `UPDATE actions SET state = 'failed', last_error = 'cancelled: no' WHERE key = $1`,
		keys["failed"].Key)
	// The same key on another inbox row is not an image build action.
	other := accept(t, s, "other")
	storetest.Exec(t, dbURL, `INSERT INTO actions (inbox_id, key, kind, target, family)
		VALUES ($1, $2, 'create-build-task', 't', 'x')`, other, buildCreate("elsewhere", 1).Key)
	got, err := s.ImageBuildActionStates(ctx, []string{keys["pending"].Key, keys["done"].Key, keys["cancelled"].Key,
		keys["failed"].Key, buildCreate("never", 1).Key, buildCreate("elsewhere", 1).Key})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{keys["pending"].Key: store.ActionPending, keys["done"].Key: store.ActionDone,
		keys["cancelled"].Key: store.ActionCancelled, keys["failed"].Key: store.ActionFailed}
	if !maps.Equal(got, want) {
		t.Fatalf("states = %v, want %v", got, want)
	}
}
