package store_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// globalChatTask is the migration creating the global chat task.
const globalChatTask = "202612141622_global_chat_task.sql"

// notGlobalChat leaves the global chat task, which every migrated
// database holds, out of a count of the tasks (tasks).
const notGlobalChat = "origin IS DISTINCT FROM 'global-chat'"

// globalEntry is a transcript entry of the global chat task read back.
type globalEntry struct {
	At                              time.Time
	Kind, Author, Detail, Body, Key string
}

// globalEntries reads the global chat task's transcript, in id order.
func globalEntries(t *testing.T, dbURL string) []globalEntry {
	t.Helper()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	rows, err := conn.Query(ctx, `SELECT e.at, e.kind, e.author, e.detail, e.body, e.key FROM transcript_entries e
		JOIN tasks t ON t.task_key = e.vikunja_id WHERE t.origin = 'global-chat' ORDER BY e.id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (globalEntry, error) {
		var e globalEntry
		err := r.Scan(&e.At, &e.Kind, &e.Author, &e.Detail, &e.Body, &e.Key)
		e.At = e.At.UTC()
		return e, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestGlobalChatTaskMigration: the migration creates the one global chat
// task (Gordon-only, in the reserved project, backlog, ask) and copies
// the global conversation into its transcript in order, each entry under
// its own key; an entry an older pod records afterwards is copied too,
// once.
func TestGlobalChatTaskMigration(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, globalChatTask); err != nil {
		t.Fatal(err)
	}
	t1, t2 := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), time.Date(2026, 12, 10, 9, 1, 0, 0, time.UTC)
	storetest.Exec(t, dbURL, `INSERT INTO global_chat_entries (at, role, author, body, key) VALUES
		($1, 'owner', '', 'hi', 'global-chat/a/owner'),
		($2, 'assistant', 'claude-opus', 'hello', 'global-chat/a/assistant'),
		($2, 'owner', '', 'taken', 'global-chat/taken/owner')`, t1, t2)
	// A transcript key the copy finds taken: the copy skips it, the
	// entry already there stays as it was.
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, source, kind, author, body, key)
		VALUES (77, 'gordon', 'owner_message', 'eric', 'first', 'global-chat/taken/owner')`)
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE key = 'global-chat/taken/owner'
		AND vikunja_id = 77 AND body = 'first'`); n != 1 {
		t.Fatalf("taken key: %d entries as first recorded, want 1", n)
	}
	id, key, err := s.GlobalChatTask(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if id < 1000000 || key != id {
		t.Fatalf("GlobalChatTask = %d, %d; want a Gordon-only id, its own key", id, key)
	}
	g, ok, err := s.GordonTaskByKey(ctx, key)
	if err != nil || !ok || g.ID != id || g.Row.Origin != store.OriginGlobalChat || g.Row.Status != store.StatusBacklog {
		t.Fatalf("GordonTaskByKey = %+v, %v, %v; want task %d of origin global-chat, backlog", g.Row, ok, err, id)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE id = $1 AND vikunja_id IS NULL AND project = 'global'
		AND title = 'Global chat' AND status = 'backlog' AND mode = 'ask'`, id); n != 1 {
		t.Fatalf("global chat task row: %d rows as created, want 1", n)
	}
	want := []globalEntry{
		{At: t1, Kind: "owner_message", Detail: "ask", Body: "hi", Key: "global-chat/a/owner"},
		{At: t2, Kind: "agent_reply", Author: "claude-opus", Detail: "ask", Body: "hello", Key: "global-chat/a/assistant"},
	}
	if got := globalEntries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("copied entries %+v\nwant %+v", got, want)
	}
	storetest.Exec(t, dbURL, `INSERT INTO global_chat_entries (at, role, author, body, key)
		VALUES ($1, 'owner', '', 'again', 'global-chat/b/owner')`, t2)
	want = append(want, globalEntry{At: t2, Kind: "owner_message", Detail: "ask", Body: "again",
		Key: "global-chat/b/owner"})
	if got := globalEntries(t, dbURL); !reflect.DeepEqual(got, want) {
		t.Fatalf("entries after an older pod's write %+v\nwant %+v", got, want)
	}
	err = execErr(dbURL, `INSERT INTO tasks (project, title, status, mode, origin)
		VALUES ('global', 'Another', 'backlog', 'ask', 'global-chat')`)
	if err == nil || !strings.Contains(err.Error(), "tasks_global_chat") {
		t.Fatalf("a second global chat task: %v, want the unique index tasks_global_chat to refuse it", err)
	}
}

// TestGlobalChatEntriesReadTheTranscript: the /v2/chat read gives the
// global chat task's owner messages and replies (not its notices, nor
// another task's entries), the latest window in display order, then
// forward from an entry id, through the web role.
func TestGlobalChatEntriesReadTheTranscript(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	webRole := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: role(t, dbURL), Web: webRole}); err != nil {
		t.Fatal(err)
	}
	web, err := store.Open(ctx, storetest.WithUser(t, dbURL, webRole, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	empty, err := web.GlobalChatEntries(ctx, -1, 2)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty GlobalChatEntries = %+v, %v; want non-nil empty slice", empty, err)
	}
	_, key, err := owner.GlobalChatTask(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []store.TranscriptEntry{
		{TaskID: key, Kind: store.KindOwnerMessage, Author: "eric", Body: "one", Key: "one"},
		{TaskID: key, Kind: store.KindAgentReply, Author: "claude-opus", Body: "two", Key: "two"},
		{TaskID: key, Kind: store.KindNotice, Author: "gordon", Body: "held", Key: "held"},
		{TaskID: 77, Kind: store.KindOwnerMessage, Author: "eric", Body: "elsewhere", Key: "elsewhere"},
		{TaskID: key, Kind: store.KindOwnerMessage, Author: "eric", Body: "three", Key: "three"},
	} {
		e.Source = store.SourceGordon
		if err := owner.RecordKeyedEntry(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := web.GlobalChatEntries(ctx, -1, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.GlobalChatEntry{{Role: store.GlobalChatAssistant, Author: "claude-opus", Body: "two", Key: "two"},
		{Role: store.GlobalChatOwner, Author: "eric", Body: "three", Key: "three"}}
	if got := chatMessages(latest); !reflect.DeepEqual(got, want) {
		t.Fatalf("latest %+v, want %+v in display order", got, want)
	}
	after, err := web.GlobalChatEntries(ctx, latest[0].ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := chatMessages(after); !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("after %+v, want %+v", got, want[1:])
	}
}

// chatMessages are entries without their ids and times.
func chatMessages(entries []store.GlobalChatEntry) []store.GlobalChatEntry {
	out := make([]store.GlobalChatEntry, len(entries))
	for i, e := range entries {
		e.ID, e.At = 0, time.Time{}
		out[i] = e
	}
	return out
}

// TestGlobalChatTaskLeftOutOfLists: the board and the inbox, the search
// (by word and by its id) and the project lists never show the global
// chat task, nor take a mark on its project.
func TestGlobalChatTaskLeftOutOfLists(t *testing.T) {
	s, _ := storetest.Open(t)
	id, _, err := s.GlobalChatTask(ctx)
	if err != nil {
		t.Fatal(err)
	}
	views, totals, err := s.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10})
	if err != nil || len(views) != 0 || len(totals) != 0 {
		t.Fatalf("Tasks = %+v, %v, %v; want none", views, totals, err)
	}
	found, err := s.SearchTasks(ctx, store.TaskSearch{Words: []string{"global"}, ID: id, Limit: 10})
	if err != nil || len(found) != 0 {
		t.Fatalf("SearchTasks = %+v, %v; want none", found, err)
	}
	projects, err := s.TaskProjects(ctx)
	if err != nil || slices.Contains(projects, "global") {
		t.Fatalf("TaskProjects = %v, %v; want no global", projects, err)
	}
	marks, err := s.ProjectMarks(ctx)
	if err != nil || len(marks) != 0 {
		t.Fatalf("ProjectMarks = %+v, %v; want none", marks, err)
	}
	if _, err := s.MarkProject(ctx, "global", store.MarkFavorite, true, "eric"); !errors.Is(err, store.ErrNoProject) {
		t.Fatalf("MarkProject(global) = %v, want ErrNoProject", err)
	}
}

// TestGlobalChatTaskStatusNeverWritten: neither a status change nor a
// close writes the global chat task's status.
func TestGlobalChatTaskStatusNeverWritten(t *testing.T) {
	s, dbURL := storetest.Open(t)
	id, key, err := s.GlobalChatTask(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ChangeRunStatus(ctx, 0, route.StatusChange{TaskID: key, Status: route.StatusRunning}); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseGordonTask(ctx, key); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE id = $1 AND status = 'backlog'`, id); n != 1 {
		t.Fatal("the global chat task's status changed, want it backlog")
	}
}

// TestGlobalChatTaskWithoutItsRow: a database without the task answers
// ErrNoGlobalChat.
func TestGlobalChatTaskWithoutItsRow(t *testing.T) {
	s, dbURL := storetest.Open(t)
	storetest.Exec(t, dbURL, `DELETE FROM tasks WHERE origin = 'global-chat'`)
	if _, _, err := s.GlobalChatTask(ctx); !errors.Is(err, store.ErrNoGlobalChat) {
		t.Fatalf("GlobalChatTask = %v, want ErrNoGlobalChat", err)
	}
}
