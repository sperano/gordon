package graph_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// notifiedAt and readAt are the fixed times of the notification tests.
var (
	notifiedAt = time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	readAt     = time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
)

// noteStore holds three notifications: 1 (task 7, read), 2 (task 8)
// and 3 (task 7), the last two unread.
func noteStore() *graphtest.Store {
	read := notifiedAt
	return &graphtest.Store{Now: readAt, Notes: []store.Notification{
		{ID: 1, Task: 7, Title: "Fix it", Project: "gordon", Kind: store.StatusWaitingOnYou, At: notifiedAt, ReadAt: &read},
		{ID: 3, Task: 7, Title: "Fix it", Project: "gordon", Kind: store.StatusReadyToMerge, At: notifiedAt},
		{ID: 2, Task: 8, Title: "Docs", Project: "wiki", Kind: store.StatusWaitingOnYou, At: notifiedAt},
	}}
}

const noteFields = `{ unread items { id task title project kind at readAt } }`

func TestNotificationsAnswersNewestFirstWithTheUnreadCount(t *testing.T) {
	wantData(t, run(t, noteStore(), `{ notifications `+noteFields+` }`), `{"notifications":{"unread":2,"items":[
		{"id":"3","task":"7","title":"Fix it","project":"gordon","kind":"READY_TO_MERGE","at":"2026-12-11T08:00:00Z","readAt":null},
		{"id":"2","task":"8","title":"Docs","project":"wiki","kind":"WAITING_ON_YOU","at":"2026-12-11T08:00:00Z","readAt":null},
		{"id":"1","task":"7","title":"Fix it","project":"gordon","kind":"WAITING_ON_YOU","at":"2026-12-11T08:00:00Z","readAt":"2026-12-11T08:00:00Z"}]}}`)
}

func TestNotificationsReadsAtMostTheLimit(t *testing.T) {
	s := &graphtest.Store{}
	for i := range graph.NotificationLimit + 1 {
		s.Notes = append(s.Notes, store.Notification{ID: int64(i + 1), Task: 1, Kind: store.StatusWaitingOnYou, At: notifiedAt})
	}
	a := run(t, s, `{ notifications { unread items { id } } }`)
	var got struct {
		Notifications struct {
			Unread int
			Items  []struct{ ID string }
		}
	}
	if err := json.Unmarshal(a.Data, &got); err != nil {
		t.Fatal(err)
	}
	n := got.Notifications
	if n.Unread != graph.NotificationLimit+1 || len(n.Items) != graph.NotificationLimit ||
		n.Items[0].ID != fmt.Sprint(graph.NotificationLimit+1) || n.Items[len(n.Items)-1].ID != "2" {
		t.Fatalf("notifications = %+v, want %d unread and ids %d down to 2", n, graph.NotificationLimit+1,
			graph.NotificationLimit+1)
	}
}

func TestNotificationsRefusesAnUnknownKind(t *testing.T) {
	s := &graphtest.Store{Notes: []store.Notification{{ID: 4, Task: 1, Kind: store.StatusDone, At: notifiedAt}}}
	wantError(t, run(t, s, `{ notifications { unread } }`), `notification 4: unknown kind "done"`, `null`)
}

func TestNotificationsPassesTheStoresError(t *testing.T) {
	s := &graphtest.Store{Fail: map[string]error{"Notifications": errors.New("db down")}}
	wantError(t, run(t, s, `{ notifications { unread } }`), "db down", `null`)
}

func TestMarkNotificationsReadUpToAnID(t *testing.T) {
	s := noteStore()
	wantData(t, run(t, s, `mutation { markNotificationsRead(upTo: "2") }`), `{"markNotificationsRead":1}`)
	wantData(t, run(t, s, `{ notifications { unread items { id readAt } } }`), `{"notifications":{"unread":1,"items":[
		{"id":"3","readAt":null},{"id":"2","readAt":"2026-12-11T09:00:00Z"},{"id":"1","readAt":"2026-12-11T08:00:00Z"}]}}`)
}

func TestMarkNotificationsReadOfOneTask(t *testing.T) {
	s := noteStore()
	wantData(t, run(t, s, `mutation { markNotificationsRead(upTo: "3", task: "7") }`), `{"markNotificationsRead":1}`)
	wantData(t, run(t, s, `{ notifications { unread items { id readAt } } }`), `{"notifications":{"unread":1,"items":[
		{"id":"3","readAt":"2026-12-11T09:00:00Z"},{"id":"2","readAt":null},{"id":"1","readAt":"2026-12-11T08:00:00Z"}]}}`)
}

func TestMarkNotificationsReadPassesTheStoresError(t *testing.T) {
	s := &graphtest.Store{Fail: map[string]error{"MarkNotificationsRead": errors.New("db down")}}
	wantError(t, run(t, s, `mutation { markNotificationsRead(upTo: "1") }`), "db down", `null`)
}
