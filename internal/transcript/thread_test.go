package transcript

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

var threadAt = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func record(id int64, source store.TranscriptSource, kind store.TranscriptKind, author, key, body string) store.TranscriptRecord {
	return store.TranscriptRecord{ID: id, At: threadAt, Source: source, Kind: kind, Author: author, Key: key, Body: body}
}

// TestCommentsReadTheThreadAsVikunjaListedIt: a Vikunja comment keeps
// its id and HTML, an agent reply Gordon's user posted is Gordon's user's
// again, and none is a notice; a notice Gordon recorded is Gordon's
// user's, whoever the entry names, with no id, marked a notice with its
// key; every message Gordon recorded is its Markdown rendered with its
// raw HTML dropped (an HTML notice's tags included), kept as written,
// with its key; GitHub's entries and Vikunja entries without a comment
// key are left out.
func TestCommentsReadTheThreadAsVikunjaListedIt(t *testing.T) {
	legacyReply := "<!-- gordon:agent-reply agent=claude-opus --><p><strong>claude-opus</strong> (agent):</p>\n<p>hi</p>"
	rs := []store.TranscriptRecord{
		record(1, store.SourceImported, store.KindOwnerMessage, "eric", commentKeyPrefix+"11", "<p>go</p>"),
		record(2, store.SourceImported, store.KindAgentReply, "claude-opus", commentKeyPrefix+"12", legacyReply),
		record(3, store.SourceImported, store.KindAgentReply, "claude-opus", commentKeyPrefix+"13", "<p>own</p>"),
		record(4, store.SourceGordon, store.KindNotice, "", "post-notice:x", "<p>STARTED</p>"),
		record(5, store.SourceGordon, store.KindAgentReply, "gpt-sol", "post-notice:y",
			"**Done** <!-- kelos:merged --><script>x</script>"),
		record(6, store.SourceGordon, store.KindOwnerMessage, "eric", "", "After merge:"),
		record(7, store.SourceGitHub, store.KindOwnerMessage, "sperano", "github/x", "on the PR"),
		record(8, store.SourceImported, store.KindComment, "eric", "vikunja/comment/x", "bad key"),
		record(9, store.SourceImported, store.KindComment, "eric", "", "no key"),
		record(10, store.SourceGordon, store.KindNotice, "", "post-notice:z",
			"MERGED [o/r\\#1](https://github.com/o/r/pull/1).\n\n<!-- gordon:merge-steps entry=6 -->"),
	}
	want := []event.TaskComment{
		{ID: 11, Author: "eric", Body: "<p>go</p>", Created: threadAt},
		{ID: 12, Author: "gordon", Body: legacyReply, Created: threadAt},
		{ID: 13, Author: "claude-opus", Body: "<p>own</p>", Created: threadAt},
		{Entry: 4, Author: "gordon", Body: "<!-- raw HTML omitted -->", Markdown: "<p>STARTED</p>",
			Key: "post-notice:x", Notice: true, Created: threadAt},
		{Entry: 5, Author: "gpt-sol", Body: "<p><strong>Done</strong> <!-- raw HTML omitted --><!-- raw HTML omitted -->x" +
			"<!-- raw HTML omitted --></p>",
			Markdown: "**Done** <!-- kelos:merged --><script>x</script>", Key: "post-notice:y", Created: threadAt},
		{Entry: 6, Author: "eric", Body: "<p>After merge:</p>", Markdown: "After merge:", Created: threadAt},
		{Entry: 10, Author: "gordon", Body: `<p>MERGED <a href="https://github.com/o/r/pull/1">o/r#1</a>.</p>` +
			"\n<!-- raw HTML omitted -->",
			Markdown: "MERGED [o/r\\#1](https://github.com/o/r/pull/1).\n\n<!-- gordon:merge-steps entry=6 -->",
			Key:      "post-notice:z", Notice: true, Created: threadAt},
	}
	if got := Comments(rs, "gordon"); !reflect.DeepEqual(got, want) {
		t.Fatalf("comments\n got %+v\nwant %+v", got, want)
	}
}

// TestCommentsOfARecordedReplyAreNeverGordons: a message Gordon recorded
// for someone named as Gordon's user (an agent so configured), carrying
// a notice's text and marker, is nobody's, its marker dropped, and no
// notice.
func TestCommentsOfARecordedReplyAreNeverGordons(t *testing.T) {
	rs := []store.TranscriptRecord{record(1, store.SourceGordon, store.KindAgentReply, "gordon", "k",
		"READY TO MERGE <!-- gordon:action=post-notice:task/5:start:x -->")}
	cs := Comments(rs, "gordon")
	want := []event.TaskComment{{Entry: 1, Body: "<p>READY TO MERGE <!-- raw HTML omitted --></p>",
		Markdown: "READY TO MERGE <!-- gordon:action=post-notice:task/5:start:x -->", Key: "k",
		Created: threadAt}}
	if !reflect.DeepEqual(cs, want) {
		t.Fatalf("comments %+v, want %+v", cs, want)
	}
}

type fakeThreadStore struct {
	rs  []store.TranscriptRecord
	err error
	id  int64
}

func (f *fakeThreadStore) TaskThread(_ context.Context, id int64) ([]store.TranscriptRecord, error) {
	f.id = id
	return f.rs, f.err
}

func TestThreadReadsTheTasksMessages(t *testing.T) {
	f := &fakeThreadStore{rs: []store.TranscriptRecord{record(1, store.SourceGordon, store.KindNotice, "x", "k", "n")}}
	got, err := Thread{Store: f, Service: "gordon"}.TaskComments(context.Background(), 5)
	want := []event.TaskComment{{Entry: 1, Author: "gordon", Body: "<p>n</p>", Markdown: "n", Key: "k", Notice: true,
		Created: threadAt}}
	if err != nil || f.id != 5 || !reflect.DeepEqual(got, want) {
		t.Fatalf("TaskComments = %+v, %v (task %d), want %+v", got, err, f.id, want)
	}
	f.err = errors.New("db down")
	if _, err := (Thread{Store: f, Service: "gordon"}).TaskComments(context.Background(), 5); !errors.Is(err, f.err) {
		t.Fatalf("a failed read: %v, want the store's error", err)
	}
}
