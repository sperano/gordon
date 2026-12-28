package store_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// titleEdits are the (author, body) pairs of the title edit entries on
// the transcript of the task keyed key, in order.
func titleEdits(t *testing.T, dbURL string, key int64) [][2]string {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT author, body FROM transcript_entries
		WHERE task_key = $1 AND source = 'gordon' AND kind = 'command' AND detail = $2 ORDER BY id`,
		key, store.TitleEditDetail)
	if err != nil {
		t.Fatal(err)
	}
	var out [][2]string
	var author, body string
	if _, err := pgx.ForEachRow(rows, []any{&author, &body}, func() error {
		out = append(out, [2]string{author, body})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestEditTaskTitle: the web role's edit sets the title, records it on
// the task's transcript as the editor's command entry and stamps who
// made it; the same title again changes nothing and records nothing.
func TestEditTaskTitle(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 101)
	for i, want := range []bool{true, false} {
		changed, err := web.EditTaskTitle(ctx, id, "Renamed", "eric")
		if err != nil || changed != want {
			t.Fatalf("edit %d = %v, %v; want %v", i, changed, err, want)
		}
	}
	if edits := titleEdits(t, dbURL, id); !reflect.DeepEqual(edits, [][2]string{{"eric", "Renamed"}}) {
		t.Fatalf("edit entries %v, want eric's one", edits)
	}
	var by string
	storetest.QueryRow(t, dbURL, `SELECT title_edited_by FROM tasks WHERE id = $1 AND title_edited_at IS NOT NULL`,
		[]any{id}, &by)
	if by != "eric" {
		t.Fatalf("edited by %q, want eric", by)
	}
	v, err := web.TaskView(ctx, id)
	if err != nil || v.Row.Title != "Renamed" {
		t.Fatalf("TaskView = %+v, %v; want the new title", v, err)
	}
}

// TestEditTaskTitleRefusals: no task, and an archived one, are refused
// and left as they are.
func TestEditTaskTitleRefusals(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 103)
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = $1`, id)
	if _, err := web.EditTaskTitle(ctx, id, "x", "eric"); !errors.Is(err, store.ErrTaskArchived) {
		t.Fatalf("archived: %v, want ErrTaskArchived", err)
	}
	var title string
	storetest.QueryRow(t, dbURL, `SELECT title FROM tasks WHERE id = $1`, []any{id}, &title)
	if title != "T" {
		t.Fatalf("archived task's title %q, want T", title)
	}
	if edits := titleEdits(t, dbURL, id); edits != nil {
		t.Fatalf("edit entries %v, want none", edits)
	}
	if _, err := web.EditTaskTitle(ctx, 999999, "x", "eric"); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("no task: %v, want ErrNoTask", err)
	}
}
