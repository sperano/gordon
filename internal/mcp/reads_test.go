package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

func TestGetTaskOwn(t *testing.T) {
	f := newFixture(t)
	for _, args := range []string{`{}`, `null`, `{"task_id":7}`} {
		r := f.call(ToolGetTask, args)
		want := `{"id":7,"vikunja_id":2080,"project":"gordon","title":"M1.6","status":"running","mode":"do",` +
			`"agent":"claude-opus","effort":"high","local":true,"manual_steps":false,"fix_suggestions":true,"own":true,` +
			`"description":"<p>Tools</p>","description_format":"html"}`
		if r.IsError || string(r.StructuredContent) != want || r.Content[0]["text"] != want {
			t.Errorf("%s: %+v\nwant %s", args, r, want)
		}
	}
	if !reflect.DeepEqual(f.observed, []string{"get_task/ok", "get_task/ok", "get_task/ok"}) {
		t.Fatalf("observed %v", f.observed)
	}
}

// TestGetTaskRelated: a related task's description is its row's, here
// edited in Gordon (Markdown).
func TestGetTaskRelated(t *testing.T) {
	r := newFixture(t).call(ToolGetTask, `{"task_id":8}`)
	want := `{"id":8,"vikunja_id":2074,"project":"gordon","title":"M1","status":"backlog","mode":"do",` +
		`"agent":"","effort":"","local":false,"manual_steps":false,"fix_suggestions":false,"own":false,` +
		`"description":"Edited *M1*","description_format":"markdown"}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
}

// TestGetTaskUnsetDescription: a row with no description yet reads as an
// empty HTML one.
func TestGetTaskUnsetDescription(t *testing.T) {
	r := newFixture(t).call(ToolGetTask, `{"task_id":9}`)
	want := `{"id":9,"vikunja_id":2108,"project":"gordon","title":"M4.7","status":"queued","mode":"discuss",` +
		`"agent":"codex","effort":"","local":false,"manual_steps":false,"fix_suggestions":false,"own":false,` +
		`"description":"","description_format":"html"}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
}

func transcriptEntries(n int) []store.TranscriptRecord {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	out := make([]store.TranscriptRecord, n)
	for i := range out {
		out[i] = store.TranscriptRecord{ID: int64(i + 1), At: at, Source: store.SourceVikunja,
			Kind: store.KindOwnerMessage, Author: "eric", Body: "<p>go</p>"}
	}
	return out
}

func TestReadTranscriptDefaultPage(t *testing.T) {
	f := newFixture(t)
	f.store.transcript = transcriptEntries(2)
	r := f.call(ToolReadTranscript, `{}`)
	entry := `{"id":%d,"at":"2026-12-06T10:00:00Z","source":"vikunja","kind":"owner_message","author":"eric","body":"<p>go</p>"}`
	want := `{"task_id":7,"entries":[` + strings.ReplaceAll(entry, "%d", "1") + "," + strings.ReplaceAll(entry, "%d", "2") + `]}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
	if f.store.read != [3]int64{7, 0, DefaultTranscriptLimit} {
		t.Fatalf("read %v", f.store.read)
	}
}

func TestReadTranscriptFullPageNamesTheNext(t *testing.T) {
	f := newFixture(t)
	f.store.transcript = transcriptEntries(5)
	r := f.call(ToolReadTranscript, `{"task_id":9,"after":1,"limit":2}`)
	var got Transcript
	if err := json.Unmarshal(r.StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	if got.TaskID != 9 || len(got.Entries) != 2 || got.Entries[0].ID != 2 || got.Next != 3 ||
		f.store.read != [3]int64{9, 1, 2} {
		t.Fatalf("%+v, read %v", got, f.store.read)
	}
}

// TestReadTranscriptLeavesNotesOut: the owner's note is no agent's to
// read, and a page whose last entry is one still names the next page
// after it.
func TestReadTranscriptLeavesNotesOut(t *testing.T) {
	f := newFixture(t)
	f.store.transcript = transcriptEntries(3)
	f.store.transcript[1].Source, f.store.transcript[1].Detail = store.SourceGordon, store.DetailNote
	r := f.call(ToolReadTranscript, `{"limit":2}`)
	var got Transcript
	if err := json.Unmarshal(r.StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Entries) != 1 || got.Entries[0].ID != 1 || got.Next != 2 {
		t.Fatalf("%+v, want entry 1 alone and next 2", got)
	}
}

func TestListRelations(t *testing.T) {
	r := newFixture(t).call(ToolListRelations, `{}`)
	want := `{"task_id":7,"relations":[` +
		`{"kind":"parent","task":{"id":8,"vikunja_id":2074,"project":"gordon","title":"M1","status":"backlog","mode":"do","agent":""}},` +
		`{"kind":"subtask","task":{"id":9,"vikunja_id":2108,"project":"gordon","title":"M4.7","status":"queued","mode":"discuss","agent":"codex"}}]}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
}

func TestListSubtasks(t *testing.T) {
	f := newFixture(t)
	r := f.call(ToolListSubtasks, `{}`)
	want := `{"task_id":7,"subtasks":[{"id":9,"vikunja_id":2108,"project":"gordon","title":"M4.7","status":"queued","mode":"discuss","agent":"codex"}]}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
	// A task without subtasks lists an empty array, not null.
	if r := f.call(ToolListSubtasks, `{"task_id":9}`); string(r.StructuredContent) != `{"task_id":9,"subtasks":[]}` {
		t.Fatalf("%s", r.StructuredContent)
	}
}
