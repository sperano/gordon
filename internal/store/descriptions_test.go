package store_test

import (
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// taskDeletedV2Version is v2 0035_task_deleted, the last
// migration before Gordon holds the descriptions.
const taskDeletedV2Version = 35

// withDescription is row with Vikunja's description d.
func withDescription(row store.TaskRow, d string) store.TaskRow {
	row.Description = &d
	return row
}

// description reads Gordon task id's description, failing the test on
// an error.
func description(t *testing.T, s *store.Store, id int64) store.TaskDescription {
	t.Helper()
	d, err := s.TaskDescription(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// html and markdown are a set description in each format.
func html(text string) store.TaskDescription {
	return store.TaskDescription{Text: text, Format: store.FormatHTML, Set: true}
}

func markdown(text string) store.TaskDescription {
	return store.TaskDescription{Text: text, Format: store.FormatMarkdown, Set: true}
}

// descriptionEdits are the edit-description entries of Vikunja task
// vikunja's transcript, as author and body pairs, oldest first.
func descriptionEdits(t *testing.T, dbURL string, vikunja int64) [][2]string {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT author, body FROM transcript_entries
		WHERE vikunja_id = $1 AND source = 'gordon' AND kind = 'command' AND detail = $2 ORDER BY id`,
		vikunja, store.DescriptionEditDetail)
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

// TestMigrateDescriptionsAfterTaskDeleted: a database migrated
// through 0035 applies 0036 on top, its imported description becoming HTML.
func TestMigrateDescriptionsAfterTaskDeleted(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, taskDeletedV2Version); err != nil {
		t.Fatal(err)
	}
	id := vikunjaTask(t, dbURL, 42, "Imported", "backlog")
	storetest.Exec(t, dbURL, `UPDATE tasks SET description = '<p>old</p>' WHERE id = $1`, id)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if d := description(t, s, id); d != html("<p>old</p>") {
		t.Fatalf("description %+v, want the imported HTML", d)
	}
}

// TestSyncFillsAnUnsetDescriptionOnly: the sync writes Vikunja's
// description into a row without one (a new row, or one synced before
// Gordon held them), and never changes it once set.
func TestSyncFillsAnUnsetDescriptionOnly(t *testing.T) {
	s, dbURL := storetest.Open(t)
	sync := func(rows ...store.TaskRow) int {
		t.Helper()
		n, err := s.SyncTasks(ctx, rows, nil)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	sync(taskRow(1, store.StatusBacklog), withDescription(taskRow(2, store.StatusBacklog), "<p>new</p>"))
	one, two := gordonID(t, s, 1), gordonID(t, s, 2)
	if d := description(t, s, one); d != (store.TaskDescription{Format: store.FormatHTML}) {
		t.Fatalf("row synced without one: %+v, want none", d)
	}
	if d := description(t, s, two); d != html("<p>new</p>") {
		t.Fatalf("new row: %+v", d)
	}
	if n := sync(withDescription(taskRow(1, store.StatusBacklog), "<p>filled</p>"),
		withDescription(taskRow(2, store.StatusBacklog), "<p>edited in Vikunja</p>")); n != 1 {
		t.Fatalf("%d rows changed, want 1: the row filled", n)
	}
	if d := description(t, s, one); d != html("<p>filled</p>") {
		t.Fatalf("unset row: %+v, want filled", d)
	}
	if d := description(t, s, two); d != html("<p>new</p>") {
		t.Fatalf("set row: %+v, want kept", d)
	}
	if n := sync(withDescription(taskRow(2, store.StatusBacklog), "<p>again</p>")); n != 0 {
		t.Fatalf("%d rows changed, want none", n)
	}
	if edits := descriptionEdits(t, dbURL, 2); edits != nil {
		t.Fatalf("edit entries %v, want none: the sync is no edit", edits)
	}
}

// TestEditTaskDescription: the web role's edit makes the description its
// Markdown, records it on the task's transcript as the editor's command
// entry, and is kept by a later sync; the same text again
// changes nothing and records nothing.
func TestEditTaskDescription(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 101)
	for i, want := range []bool{true, false} {
		changed, err := web.EditTaskDescription(ctx, id, "Do *it*", "eric")
		if err != nil || changed != want {
			t.Fatalf("edit %d = %v, %v; want %v", i, changed, err, want)
		}
	}
	if edits := descriptionEdits(t, dbURL, 101); !reflect.DeepEqual(edits, [][2]string{{"eric", "Do *it*"}}) {
		t.Fatalf("edit entries %v, want eric's one", edits)
	}
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{withDescription(taskRow(101, store.StatusBacklog), "<p>v</p>")}, nil); err != nil {
		t.Fatal(err)
	}
	if d := description(t, owner, id); d != markdown("Do *it*") {
		t.Fatalf("after a sync: %+v, want the edit", d)
	}
	var by string
	storetest.QueryRow(t, dbURL, `SELECT description_edited_by FROM tasks WHERE id = $1 AND description_edited_at IS NOT NULL`,
		[]any{id}, &by)
	if by != "eric" {
		t.Fatalf("edited by %q, want eric", by)
	}
	v, err := web.TaskView(ctx, id)
	if err != nil || v.Description == nil || *v.Description != "Do *it*" || v.DescriptionFormat != store.FormatMarkdown {
		t.Fatalf("TaskView = %+v, %v; want the Markdown edit", v, err)
	}
}

// TestEditTaskDescriptionRefusals: no task, and an archived one, are
// refused and left as they are.
func TestEditTaskDescriptionRefusals(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 103)
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = $1`, id)
	if _, err := web.EditTaskDescription(ctx, id, "x", "eric"); !errors.Is(err, store.ErrTaskArchived) {
		t.Fatalf("archived: %v, want ErrTaskArchived", err)
	}
	if d := description(t, owner, id); d.Set {
		t.Fatalf("archived task's description %+v, want none", d)
	}
	if _, err := web.EditTaskDescription(ctx, 999999, "x", "eric"); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("no task: %v, want ErrNoTask", err)
	}
}

// TestEditDescriptionWithoutVikunja: a task without a Vikunja task takes
// the edit, recorded on its transcript, keyed by its Gordon id.
func TestEditDescriptionWithoutVikunja(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonOnly(t, dbURL, "Gordon only", "backlog")
	if changed, err := web.EditTaskDescription(ctx, id, "here", "eric"); err != nil || !changed {
		t.Fatalf("edit = %v, %v; want a change", changed, err)
	}
	if d := description(t, owner, id); d != markdown("here") {
		t.Fatalf("description %+v", d)
	}
	var n int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE detail = $1 AND vikunja_id = $2`,
		[]any{store.DescriptionEditDetail, id}, &n)
	if n != 1 {
		t.Fatalf("%d edit entries on task key %d, want 1", n, id)
	}
}

// TestTaskBriefByVikunjaID: a run's prompt reads its row's title and
// description; ErrNoTask without a row.
func TestTaskBriefByVikunjaID(t *testing.T) {
	s, _ := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{withDescription(taskRow(1, store.StatusBacklog), "<p>d</p>"),
		taskRow(2, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	if b, err := s.TaskBriefByVikunjaID(ctx, 1); err != nil || b != (store.TaskBrief{Title: "T", Description: html("<p>d</p>")}) {
		t.Fatalf("brief = %+v, %v", b, err)
	}
	if b, err := s.TaskBriefByVikunjaID(ctx, 2); err != nil ||
		b != (store.TaskBrief{Title: "T", Description: store.TaskDescription{Format: store.FormatHTML}}) {
		t.Fatalf("brief without a description = %+v, %v", b, err)
	}
	if _, err := s.TaskBriefByVikunjaID(ctx, 3); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("no row: %v, want ErrNoTask", err)
	}
	if _, err := s.TaskDescription(ctx, 999999); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("TaskDescription of no task: %v, want ErrNoTask", err)
	}
}

// TestWebRoleWritesOnlyTheDescription: the web role, which edits a
// description, may change no other task column, nor insert a transcript
// entry itself (the edit's is the trigger's).
func TestWebRoleWritesOnlyTheDescription(t *testing.T) {
	_, _, dbURL, name := webRole(t)
	conn := roleConn(t, dbURL, name)
	for _, q := range []string{`UPDATE tasks SET title = 'x'`, `UPDATE tasks SET status = 'done'`,
		`UPDATE tasks SET archived_at = NULL`,
		`INSERT INTO transcript_entries (vikunja_id, source, kind) VALUES (101, 'gordon', 'command')`} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
}

// lockWaitTries is how many times the archive race test looks for the
// edit waiting on the row lock before it gives up (each look is a new
// connection).
const lockWaitTries = 1000

// TestEditTaskDescriptionArchivedWhileWaiting: an edit waiting on the
// row lock of a task that gets archived meanwhile leaves it as it is.
func TestEditTaskDescriptionArchivedWhileWaiting(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 104)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	if _, err := tx.Exec(ctx, `UPDATE tasks SET archived_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	type result struct {
		changed bool
		err     error
	}
	done := make(chan result, 1)
	go func() {
		changed, err := web.EditTaskDescription(ctx, id, "late", "eric")
		done <- result{changed, err}
	}()
	waitForLockWait(t, dbURL)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.err != nil || r.changed {
		t.Fatalf("edit = %v, %v; want unchanged", r.changed, r.err)
	}
	if d := description(t, owner, id); d.Set {
		t.Fatalf("archived task's description %+v, want none", d)
	}
}

// waitForLockWait returns once a backend of the test's database waits on
// a lock.
func waitForLockWait(t *testing.T, dbURL string) {
	t.Helper()
	for range lockWaitTries {
		var waiting bool
		storetest.QueryRow(t, dbURL, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`, nil, &waiting)
		if waiting {
			return
		}
	}
	t.Fatal("no backend waits on a lock")
}

// TestEditAskDescriptionLimit: an ask agent's changes of one task stop
// at MaxAskDescriptionEditsPerTask within AgentCommandWindow, refused
// and left unwritten; the current text still answers unchanged, another
// agent and the owner still edit, and an edit older than the window no
// longer counts. The limit is per task: the same agent still changes
// another task.
func TestEditAskDescriptionLimit(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	rows := []store.TaskRow{taskRow(101, store.StatusBacklog), taskRow(103, store.StatusBacklog)}
	if _, err := owner.SyncTasks(ctx, rows, nil); err != nil {
		t.Fatal(err)
	}
	ws := workerStore(t, owner, dbURL)
	id := gordonID(t, owner, 101)
	last := ""
	for i := range store.MaxAskDescriptionEditsPerTask {
		last = "edit " + strconv.Itoa(i)
		if changed, err := ws.EditAskDescription(ctx, id, last, "claude-opus"); err != nil || !changed {
			t.Fatalf("edit %d = %v, %v; want changed", i, changed, err)
		}
	}
	if _, err := ws.EditAskDescription(ctx, id, "one too many", "claude-opus"); !errors.Is(err, store.ErrAgentCommandLimit) {
		t.Fatalf("past the limit: %v, want ErrAgentCommandLimit", err)
	}
	if d := description(t, owner, id); d != markdown(last) {
		t.Fatalf("after the refusal: %+v, want %q", d, last)
	}
	if n := len(descriptionEdits(t, dbURL, 101)); n != store.MaxAskDescriptionEditsPerTask {
		t.Fatalf("%d edit entries, want %d", n, store.MaxAskDescriptionEditsPerTask)
	}
	if changed, err := ws.EditAskDescription(ctx, id, last, "claude-opus"); err != nil || changed {
		t.Fatalf("current text at the limit = %v, %v; want unchanged", changed, err)
	}
	if changed, err := ws.EditAskDescription(ctx, gordonID(t, owner, 103), "other task", "claude-opus"); err != nil || !changed {
		t.Fatalf("same agent, other task = %v, %v; want changed", changed, err)
	}
	if changed, err := ws.EditAskDescription(ctx, id, "other agent", "gpt-sol"); err != nil || !changed {
		t.Fatalf("other agent = %v, %v; want changed", changed, err)
	}
	if changed, err := owner.EditTaskDescription(ctx, id, "owner", "claude-opus"); err != nil || !changed {
		t.Fatalf("owner's editor = %v, %v; want changed, uncounted", changed, err)
	}
	storetest.Exec(t, dbURL, `UPDATE transcript_entries SET at = now() - make_interval(secs => $1) - interval '1 minute'
		WHERE vikunja_id = 101 AND detail = $2`, store.AgentCommandWindow.Seconds(), store.DescriptionEditDetail)
	if changed, err := ws.EditAskDescription(ctx, id, "after the window", "claude-opus"); err != nil || !changed {
		t.Fatalf("after the window = %v, %v; want changed", changed, err)
	}
}

// TestEditAskDescriptionRefusals: no task, and an archived one, are
// refused as EditTaskDescription refuses them.
func TestEditAskDescriptionRefusals(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	if _, err := owner.SyncTasks(ctx, []store.TaskRow{taskRow(103, store.StatusBacklog)}, nil); err != nil {
		t.Fatal(err)
	}
	ws := workerStore(t, owner, dbURL)
	id := gordonID(t, owner, 103)
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = $1`, id)
	if _, err := ws.EditAskDescription(ctx, id, "x", "claude-opus"); !errors.Is(err, store.ErrTaskArchived) {
		t.Fatalf("archived: %v, want ErrTaskArchived", err)
	}
	if _, err := ws.EditAskDescription(ctx, 999999, "x", "claude-opus"); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("no task: %v, want ErrNoTask", err)
	}
}
