package mcp

import (
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/upstream"
)

func TestToolsRefuseTasksOutsideTheScope(t *testing.T) {
	f := newFixture(t)
	// 10 exists but is unrelated, 99 does not exist: the same refusal.
	for _, id := range []string{"10", "99"} {
		for _, tool := range []string{ToolGetTask, ToolReadTranscript, ToolListRelations, ToolListSubtasks, ToolListAttachments} {
			msg := f.callError(tool, `{"task_id":`+id+`}`)
			if msg != "task "+id+" is neither your task nor directly related to it" {
				t.Errorf("%s %s: %q", tool, id, msg)
			}
		}
	}
	if f.observed[0] != "get_task/refused" || f.store.read != [3]int64{} {
		t.Fatalf("observed %v, transcript read %v", f.observed, f.store.read)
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
