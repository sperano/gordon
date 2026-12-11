package mcp

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

func TestToolsRefuseTasksOutsideTheScope(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	// 10 exists but is unrelated, 11 is related to the parent only (two
	// relations away), 99 does not exist: the same refusal.
	for _, id := range []string{"10", "11", "99"} {
		for _, tool := range []string{ToolGetTask, ToolReadTranscript, ToolListRelations, ToolListSubtasks,
			ToolListAttachments, ToolGetAttachment} {
			msg := f.callError(tool, `{"task_id":`+id+attachmentArg(tool)+`}`)
			if msg != "task "+id+" is neither your task nor directly related to it" {
				t.Errorf("%s %s: %q", tool, id, msg)
			}
		}
	}
	if f.observed[0] != "get_task/refused" || f.store.read != [3]int64{} || f.store.contentReads != 0 {
		t.Fatalf("observed %v, transcript read %v, content read %d", f.observed, f.store.read, f.store.contentReads)
	}
}

// attachmentArg is the extra argument a tool needs to reach its scope
// check.
func attachmentArg(tool string) string {
	if tool == ToolGetAttachment {
		return `,"attachment_id":3`
	}
	return ""
}

func TestRelatedTaskListsOnlyRelationsInScope(t *testing.T) {
	f := newFixture(t)
	// The parent 8 has the own task 7 and 11 as subtasks, and blocks 9.
	f.store.relations[8] = []store.RelatedTask{
		{Kind: store.RelatedBlocking, ID: 9, Row: subtaskRow},
		{Kind: store.RelatedSubtask, ID: 7, Row: ownRow},
		{Kind: store.RelatedSubtask, ID: 11, Row: secondHopRow},
	}
	r := f.call(ToolListRelations, `{"task_id":8}`)
	want := `{"task_id":8,"relations":[` +
		`{"kind":"blocking","task":{"id":9,"vikunja_id":2108,"project":"gordon","title":"M4.7","status":"queued","mode":"discuss","agent":"codex"}},` +
		`{"kind":"subtask","task":{"id":7,"vikunja_id":2080,"project":"gordon","title":"M1.6","status":"running","mode":"do","agent":"claude-opus"}}]}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
	r = f.call(ToolListSubtasks, `{"task_id":8}`)
	want = `{"task_id":8,"subtasks":[{"id":7,"vikunja_id":2080,"project":"gordon","title":"M1.6","status":"running","mode":"do","agent":"claude-opus"}]}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
}

func TestOwnTaskWithoutRowIsNotFound(t *testing.T) {
	f := newFixture(t)
	delete(f.store.rows, ownTask)
	msg := f.callError(ToolGetTask, `{}`)
	if msg != "your task has no Gordon row yet: the task sync adds it within minutes" ||
		!reflect.DeepEqual(f.observed, []string{"get_task/not_found"}) {
		t.Fatalf("%q, observed %v", msg, f.observed)
	}
}

func TestFailedReadsAreUnavailable(t *testing.T) {
	f := newFixture(t)
	f.store.err = errors.New("db down")
	if msg := f.callError(ToolGetTask, `{}`); msg != "task row unavailable, retry later" {
		t.Errorf("row: %q", msg)
	}
	f.store.err, f.store.relErr = nil, errors.New("db down")
	if msg := f.callError(ToolGetTask, `{"task_id":8}`); msg != "task relations unavailable, retry later" {
		t.Errorf("scope: %q", msg)
	}
	if msg := f.callError(ToolReadTranscript, `{}`); msg != "transcript unavailable, retry later" {
		t.Errorf("transcript: %q", msg)
	}
	if msg := f.callError(ToolListRelations, `{}`); msg != "task relations unavailable, retry later" {
		t.Errorf("relations: %q", msg)
	}
	f.store.relErr = nil
	f.vikunja.err = &upstream.Error{Provider: upstream.ProviderVikunja, Class: upstream.Unavailable}
	if msg := f.callError(ToolGetTask, `{}`); msg != "task description unavailable, retry later" {
		t.Errorf("vikunja: %q", msg)
	}
	f.vikunja.err = &upstream.Error{Provider: upstream.ProviderVikunja, Class: upstream.NotFound}
	if msg := f.callError(ToolGetTask, `{}`); msg != "task description not found in Vikunja" {
		t.Errorf("vikunja 404: %q", msg)
	}
	want := []string{"get_task/unavailable", "get_task/unavailable", "read_transcript/unavailable",
		"list_relations/unavailable", "get_task/unavailable", "get_task/not_found"}
	if !reflect.DeepEqual(f.observed, want) {
		t.Fatalf("observed %v", f.observed)
	}
}
