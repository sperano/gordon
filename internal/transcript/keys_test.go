package transcript

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// TestImportKeysAreTheDeliveries: the keys the Vikunja import records a
// task's creation and a comment under are the keys their webhook
// deliveries record them under, so neither path duplicates the other.
func TestImportKeysAreTheDeliveries(t *testing.T) {
	created, err := event.ParseVikunja([]byte(`{"event_name":"task.created","data":{"task":{"id":2077}}}`))
	if err != nil || created.DeliveryKey != TaskCreatedKey(2077) {
		t.Fatalf("task.created key %q (%v), want %q", created.DeliveryKey, err, TaskCreatedKey(2077))
	}
	comment, err := event.ParseVikunja([]byte(
		`{"event_name":"task.comment.created","data":{"task":{"id":2077},"comment":{"id":9}}}`))
	if err != nil || comment.RequestKey != CommentKey(9) {
		t.Fatalf("comment key %q (%v), want %q", comment.RequestKey, err, CommentKey(9))
	}
}

// TestCommentEntries: Comment builds the entry a comment delivery records
// (TestVikunjaCommentKinds), but for its key: an owner's message, and an
// agent's reply Gordon's user posted, by the agent.
func TestCommentEntries(t *testing.T) {
	cfg := config()
	ref := "https://vikunja.example/tasks/2077#comment-9113"
	got := Comment(cfg, taskID, 9113, vowner, "<p>hello</p>")
	want := store.TranscriptEntry{TaskID: taskID, Source: store.SourceVikunja, Kind: store.KindOwnerMessage,
		Author: vowner, Body: "<p>hello</p>", Ref: ref}
	if got != want {
		t.Fatalf("owner's Comment = %+v, want %+v", got, want)
	}
	reply := notice.AgentReplyText("claude-opus", "hello")
	got = Comment(cfg, taskID, 9113, "gordon", reply)
	want = store.TranscriptEntry{TaskID: taskID, Source: store.SourceVikunja, Kind: store.KindAgentReply,
		Author: "claude-opus", Body: reply, Ref: ref}
	if got != want {
		t.Fatalf("agent's Comment = %+v, want %+v", got, want)
	}
}

// TestTaskCreatedMatchesTheDeliveryEntry: TaskCreated builds the entry a
// task.created delivery records, but for its key.
func TestTaskCreatedMatchesTheDeliveryEntry(t *testing.T) {
	cfg := config()
	sent := event.Task{ID: taskID, ProjectID: projectID, Title: "T", Description: "<p>d</p>", CreatedBy: vowner}
	want := Of(cfg, taskCreated(sent), route.State{}, route.Decision{}).Entries[0]
	want.Key = ""
	if got := TaskCreated(cfg, sent, "someone"); got != want {
		t.Fatalf("TaskCreated = %+v, want %+v", got, want)
	}
}
