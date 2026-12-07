package transcript

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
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

// TestCommentMatchesTheDeliveryEntry: Comment and TaskCreated build the
// entry a delivery records, but for its key.
func TestCommentMatchesTheDeliveryEntry(t *testing.T) {
	cfg := config()
	ev := vikunjaComment(vowner, projectID)
	want := Of(cfg, ev, route.State{}).Entries[0]
	want.Key = ""
	got := Comment(cfg, taskID, ev.Vikunja.Comment.ID, ev.Actor, ev.Vikunja.Comment.Body)
	if got != want {
		t.Fatalf("Comment = %+v, want %+v", got, want)
	}
	sent := event.Task{ID: taskID, ProjectID: projectID, Title: "T", Description: "<p>d</p>", CreatedBy: vowner}
	want = Of(cfg, taskCreated(sent), route.State{}).Entries[0]
	want.Key = ""
	if got := TaskCreated(cfg, sent, "someone"); got != want {
		t.Fatalf("TaskCreated = %+v, want %+v", got, want)
	}
}
