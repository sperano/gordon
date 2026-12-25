package graph_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// repliedAt is the fixed time of the unread chats' replies.
var repliedAt = time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)

const unreadChatsQuery = `{ inbox { unreadChats { task kind project title unread lastReplyAt } } }`

func TestInboxListsTheUnreadChats(t *testing.T) {
	s := &graphtest.Store{UnreadChatList: []store.UnreadChat{
		{Task: 4, Origin: store.OriginGlobalChat, Project: "global", Title: "Global chat", Unread: 2, LastReplyAt: repliedAt},
		{Task: 9, Origin: store.OriginProjectChat, Project: "sillage", Title: "sillage chat", Unread: 1,
			LastReplyAt: repliedAt.Add(-time.Hour)},
	}}
	wantData(t, run(t, s, unreadChatsQuery), `{"inbox":{"unreadChats":[
		{"task":"4","kind":"GLOBAL_CHAT","project":null,"title":"Global chat","unread":2,"lastReplyAt":"2026-12-25T09:00:00Z"},
		{"task":"9","kind":"PROJECT_CHAT","project":"sillage","title":"sillage chat","unread":1,"lastReplyAt":"2026-12-25T08:00:00Z"}]}}`)
}

func TestInboxUnreadChatsReadAtMostTheLimit(t *testing.T) {
	s := &graphtest.Store{}
	for i := range graph.UnreadChatLimit + 1 {
		s.UnreadChatList = append(s.UnreadChatList, store.UnreadChat{Task: int64(i + 1), Origin: store.OriginProjectChat,
			Project: "p", Title: "p chat", Unread: 1, LastReplyAt: repliedAt})
	}
	a := run(t, s, `{ inbox { unreadChats { task } } }`)
	var got struct {
		Inbox struct{ UnreadChats []struct{ Task string } }
	}
	if err := json.Unmarshal(a.Data, &got); err != nil {
		t.Fatal(err)
	}
	chats := got.Inbox.UnreadChats
	if len(chats) != graph.UnreadChatLimit || chats[0].Task != "1" || chats[len(chats)-1].Task != fmt.Sprint(graph.UnreadChatLimit) {
		t.Fatalf("unreadChats = %+v, want tasks 1 to %d", chats, graph.UnreadChatLimit)
	}
}

func TestInboxUnreadChatsRefusesATaskThatIsNoChat(t *testing.T) {
	s := &graphtest.Store{UnreadChatList: []store.UnreadChat{{Task: 3, Title: "Fix", Unread: 1, LastReplyAt: repliedAt}}}
	wantError(t, run(t, s, unreadChatsQuery), `unread chat 3: origin "" is no chat`, `null`)
}

func TestInboxUnreadChatsPassesTheStoresError(t *testing.T) {
	s := &graphtest.Store{Fail: map[string]error{"UnreadChats": errors.New("db down")}}
	wantError(t, run(t, s, unreadChatsQuery), "db down", `null`)
}

func TestInboxReadsNoUnreadChatUnlessSelected(t *testing.T) {
	s := &graphtest.Store{}
	wantData(t, run(t, s, `{ inbox { review { id } } }`), `{"inbox":{"review":[]}}`)
	if n := s.Reads["UnreadChats"]; n != 0 {
		t.Errorf("UnreadChats read %d times, want none", n)
	}
}

// chatView is task id, a chat task of origin.
func chatView(id int64, origin store.TaskOrigin) store.TaskView {
	v := view(id, store.StatusBacklog, 0)
	v.Row.Origin = origin
	return v
}

func TestMarkChatReadMovesTheMarkForwardOnly(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{chatView(4, store.OriginGlobalChat), chatView(9, store.OriginProjectChat)}}
	wantData(t, run(t, s, `mutation { markChatRead(task: "9", upTo: "120") }`), `{"markChatRead":true}`)
	wantData(t, run(t, s, `mutation { markChatRead(task: "9", upTo: "100") }`), `{"markChatRead":false}`)
	wantData(t, run(t, s, `mutation { markChatRead(task: "4", upTo: "7") }`), `{"markChatRead":true}`)
	if want := map[int64]int64{4: 7, 9: 120}; !reflect.DeepEqual(s.ChatReads, want) {
		t.Fatalf("marks = %v, want %v", s.ChatReads, want)
	}
}

func TestMarkChatReadRefusesATaskThatIsNoChat(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{view(3, store.StatusReview, 0)}}
	wantError(t, run(t, s, `mutation { markChatRead(task: "3", upTo: "1") }`), graph.ErrNotChat.Error(), `null`)
}

func TestMarkChatReadRefusesABadID(t *testing.T) {
	s := &graphtest.Store{Views: []store.TaskView{chatView(4, store.OriginGlobalChat)}}
	wantError(t, run(t, s, `mutation { markChatRead(task: "4", upTo: "0") }`), graph.ErrBadID.Error(), `null`)
	if s.ChatReads != nil {
		t.Fatalf("marks = %v, want none", s.ChatReads)
	}
}

func TestMarkChatReadPassesTheStoresError(t *testing.T) {
	s := &graphtest.Store{Fail: map[string]error{"MarkChatRead": errors.New("db down")}}
	wantError(t, run(t, s, `mutation { markChatRead(task: "4", upTo: "1") }`), "db down", `null`)
}

// TestChatReadsComplexity: unreadChats weighs the most chats it lists,
// and markChatRead a command's cost.
func TestChatReadsComplexity(t *testing.T) {
	cfg := graph.NewConfig(&graph.Resolver{})
	if got, want := cfg.Complexity.Inbox.UnreadChats(3), 1+3+graph.UnreadChatLimit; got != want {
		t.Errorf("unreadChats complexity = %d, want %d", got, want)
	}
	if got, want := cfg.Complexity.Mutation.MarkChatRead(3, 1, 1), 3+graph.CommandCost; got != want {
		t.Errorf("markChatRead complexity = %d, want %d", got, want)
	}
}
