package store_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

const chatReadsMigration = "202612252155_chat_reads.sql"

// chatReadStores are the owner's and the web role's stores on one
// database, and its URL: the web role is the one that reads and marks.
func chatReadStores(t *testing.T) (owner, web *store.Store, dbURL string) {
	t.Helper()
	owner, dbURL = storetest.Open(t)
	webName := role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Worker: role(t, dbURL), Web: webName}); err != nil {
		t.Fatal(err)
	}
	web, err := store.Open(ctx, storetest.WithUser(t, dbURL, webName, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(web.Close)
	return owner, web, dbURL
}

// chatEntry records an entry of kind on task at at and answers its id.
func chatEntry(t *testing.T, dbURL string, task int64, kind, at string) int64 {
	t.Helper()
	var id int64
	storetest.QueryRow(t, dbURL, `INSERT INTO transcript_entries (task_key, at, source, kind, author, detail, body)
		VALUES ($1, $2, 'gordon', $3, 'claude', 'ask', 'text') RETURNING id`, []any{task, at, kind}, &id)
	return id
}

// unreadChats reads the unread chats through s, failing the test on an error.
func unreadChats(t *testing.T, s *store.Store) []store.UnreadChat {
	t.Helper()
	got, err := s.UnreadChats(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestUnreadChatsListsRepliesPastTheMark: a chat is listed while an
// agent reply is past its mark, with the count and time of those
// replies, the most recent reply first; owner messages, notices, a
// task's replies and a chat read through its last reply are not.
func TestUnreadChatsListsRepliesPastTheMark(t *testing.T) {
	owner, web, dbURL := chatReadStores(t)
	global, err := owner.GlobalChatTask(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sillage, err := owner.ProjectChatTask(ctx, "sillage")
	if err != nil {
		t.Fatal(err)
	}
	quiet, err := owner.ProjectChatTask(ctx, "gordon")
	if err != nil {
		t.Fatal(err)
	}
	var task int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, mode, status) VALUES ('sillage', 'Fix', 'ask', 'review')
		RETURNING id`, nil, &task)
	chatEntry(t, dbURL, task, "agent_reply", "2026-12-25T10:00:00Z")
	read := chatEntry(t, dbURL, global, "agent_reply", "2026-12-25T08:00:00Z")
	if moved, err := web.MarkChatRead(ctx, global, read); err != nil || !moved {
		t.Fatalf("MarkChatRead = %v, %v; want moved", moved, err)
	}
	chatEntry(t, dbURL, global, "owner_message", "2026-12-25T08:30:00Z")
	chatEntry(t, dbURL, global, "agent_reply", "2026-12-25T09:00:00Z")
	chatEntry(t, dbURL, sillage, "agent_reply", "2026-12-25T07:00:00Z")
	chatEntry(t, dbURL, sillage, "notice", "2026-12-25T11:00:00Z")
	chatEntry(t, dbURL, sillage, "agent_reply", "2026-12-25T07:30:00Z")
	last := chatEntry(t, dbURL, quiet, "agent_reply", "2026-12-25T12:00:00Z")
	if _, err := web.MarkChatRead(ctx, quiet, last); err != nil {
		t.Fatal(err)
	}
	want := []store.UnreadChat{
		{Task: global, Origin: store.OriginGlobalChat, Project: "global", Title: "Global chat", Unread: 1,
			LastReplyAt: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)},
		{Task: sillage, Origin: store.OriginProjectChat, Project: "sillage", Title: "sillage chat", Unread: 2,
			LastReplyAt: time.Date(2026, 12, 25, 7, 30, 0, 0, time.UTC)},
	}
	got := unreadChats(t, web)
	for i := range got {
		got[i].LastReplyAt = got[i].LastReplyAt.UTC()
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("UnreadChats = %+v, want %+v", got, want)
	}
	if got, err := web.UnreadChats(ctx, 1); err != nil || len(got) != 1 || got[0].Task != global {
		t.Fatalf("UnreadChats(1) = %+v, %v; want the global chat alone", got, err)
	}
}

// TestMarkChatReadMovesForwardOnly: a mark moves forward, never back,
// stops at the chat's last entry (a reply recorded after a mark past it
// is unread), and a task that is no chat is refused.
func TestMarkChatReadMovesForwardOnly(t *testing.T) {
	owner, web, dbURL := chatReadStores(t)
	chat, err := owner.ProjectChatTask(ctx, "sillage")
	if err != nil {
		t.Fatal(err)
	}
	first := chatEntry(t, dbURL, chat, "agent_reply", "2026-12-25T07:00:00Z")
	second := chatEntry(t, dbURL, chat, "agent_reply", "2026-12-25T08:00:00Z")
	if moved, err := web.MarkChatRead(ctx, chat, second); err != nil || !moved {
		t.Fatalf("MarkChatRead(second) = %v, %v; want moved", moved, err)
	}
	if moved, err := web.MarkChatRead(ctx, chat, first); err != nil || moved {
		t.Fatalf("MarkChatRead(first) = %v, %v; want not moved", moved, err)
	}
	if moved, err := web.MarkChatRead(ctx, chat, second); err != nil || moved {
		t.Fatalf("MarkChatRead(second) again = %v, %v; want not moved", moved, err)
	}
	if moved, err := web.MarkChatRead(ctx, chat, second+1000); err != nil || moved {
		t.Fatalf("MarkChatRead(past the last entry) = %v, %v; want not moved", moved, err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM chat_reads WHERE task_id = $1 AND read_through = $2`,
		chat, second); n != 1 {
		t.Fatal("the mark is not at the chat's last entry")
	}
	later := chatEntry(t, dbURL, chat, "agent_reply", "2026-12-25T09:00:00Z")
	if got := unreadChats(t, web); len(got) != 1 || got[0].Task != chat || got[0].Unread != 1 {
		t.Fatalf("UnreadChats = %+v; want the chat with its one later reply", got)
	}
	if moved, err := web.MarkChatRead(ctx, chat, later); err != nil || !moved {
		t.Fatalf("MarkChatRead(later) = %v, %v; want moved", moved, err)
	}
	if got := unreadChats(t, web); len(got) != 0 {
		t.Fatalf("UnreadChats = %+v; want none", got)
	}
	var task int64
	storetest.QueryRow(t, dbURL, `INSERT INTO tasks (project, title, mode, status) VALUES ('sillage', 'Fix', 'ask', 'review')
		RETURNING id`, nil, &task)
	if _, err := web.MarkChatRead(ctx, task, 1); !errors.Is(err, store.ErrNotChat) {
		t.Fatalf("MarkChatRead(a task) = %v; want ErrNotChat", err)
	}
	if _, err := web.MarkChatRead(ctx, task+1000, 1); !errors.Is(err, store.ErrNotChat) {
		t.Fatalf("MarkChatRead(no task) = %v; want ErrNotChat", err)
	}
}

// TestUnreadChatsMarksAChatWithoutEntries: a chat with no entry yet is
// marked at 0, its first reply is unread, and a deleted chat is not listed.
func TestUnreadChatsMarksAChatWithoutEntries(t *testing.T) {
	owner, web, dbURL := chatReadStores(t)
	chat, err := owner.ProjectChatTask(ctx, "sillage")
	if err != nil {
		t.Fatal(err)
	}
	if moved, err := web.MarkChatRead(ctx, chat, 5); err != nil || !moved {
		t.Fatalf("MarkChatRead = %v, %v; want the first mark", moved, err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM chat_reads WHERE task_id = $1 AND read_through = 0`, chat); n != 1 {
		t.Fatal("the empty chat's mark is not 0")
	}
	chatEntry(t, dbURL, chat, "agent_reply", "2026-12-25T07:00:00Z")
	if got := unreadChats(t, web); len(got) != 1 || got[0].Unread != 1 {
		t.Fatalf("UnreadChats = %+v; want the chat's first reply", got)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET deleted_at = now() WHERE id = $1`, chat)
	if got := unreadChats(t, web); len(got) != 0 {
		t.Fatalf("UnreadChats = %+v; want none once the chat is deleted", got)
	}
}

// TestChatReadsBackfillMarksExistingReplies: the migration marks every
// chat read through its last entry, so no reply recorded before it is
// listed, while a later one is.
func TestChatReadsBackfillMarksExistingReplies(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2Before(ctx, chatReadsMigration); err != nil {
		t.Fatal(err)
	}
	global, err := s.GlobalChatTask(ctx)
	if err != nil {
		t.Fatal(err)
	}
	chat, err := s.ProjectChatTask(ctx, "sillage")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProjectChatTask(ctx, "gordon"); err != nil {
		t.Fatal(err)
	}
	chatEntry(t, dbURL, global, "agent_reply", "2026-12-25T07:00:00Z")
	last := chatEntry(t, dbURL, global, "owner_message", "2026-12-25T08:00:00Z")
	chatEntry(t, dbURL, chat, "agent_reply", "2026-12-25T07:00:00Z")
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM chat_reads`); n != 2 {
		t.Fatalf("%d chat marks, want 2 (the chats with entries)", n)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM chat_reads WHERE task_id = $1 AND read_through = $2`,
		global, last); n != 1 {
		t.Fatal("the global chat is not marked through its last entry")
	}
	if got := unreadChats(t, s); len(got) != 0 {
		t.Fatalf("UnreadChats = %+v; want none after the backfill", got)
	}
	chatEntry(t, dbURL, chat, "agent_reply", "2026-12-25T09:00:00Z")
	if got := unreadChats(t, s); len(got) != 1 || got[0].Task != chat {
		t.Fatalf("UnreadChats = %+v; want the sillage chat's new reply", got)
	}
}
