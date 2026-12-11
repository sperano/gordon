package mcp

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// gordonOnlyID is the Gordon id of a task of the own task's project,
// related to it, without a Vikunja task.
const gordonOnlyID = 13

var gordonOnlyRow = store.TaskRow{Project: "gordon", Title: "Gordon only", Status: store.StatusBacklog,
	Mode: store.ModeDo}

// withGordonOnly adds the task without a Vikunja task to f (its fake
// store keys rows by task key: a Gordon-only task's is its Gordon id),
// and fails every Vikunja read, which nothing about that task may make.
func withGordonOnly(f *fixture) {
	f.store.rows[gordonOnlyID] = gordonRow{gordonOnlyID, gordonOnlyRow}
	f.store.relations[7] = append(f.store.relations[7],
		store.RelatedTask{Kind: store.RelatedRelated, ID: gordonOnlyID, Row: gordonOnlyRow})
	f.store.descriptions[gordonOnlyID] = store.TaskDescription{Text: "Only *here*", Format: store.FormatMarkdown, Set: true}
	f.vikunja.err = &upstream.Error{Class: upstream.Unauthorized}
}

// TestGetTaskWithoutVikunja: a related task without a Vikunja task reads
// without vikunja_id and with its row's description, and Vikunja is not
// asked.
func TestGetTaskWithoutVikunja(t *testing.T) {
	f := newFixture(t)
	withGordonOnly(f)
	r := f.call(ToolGetTask, `{"task_id":13}`)
	want := `{"id":13,"project":"gordon","title":"Gordon only","status":"backlog","mode":"do",` +
		`"agent":"","effort":"","local":false,"manual_steps":false,"fix_suggestions":false,"own":false,` +
		`"description":"Only *here*","description_format":"markdown"}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
}

// TestAttachmentsWithoutVikunja: a task without a Vikunja task lists and
// gets the attachments Gordon holds of it, without asking Vikunja.
func TestAttachmentsWithoutVikunja(t *testing.T) {
	f := newFixture(t)
	withGordonOnly(f)
	r := f.call(ToolListAttachments, `{"task_id":13}`)
	if want := `{"task_id":13,"attachments":[]}`; r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
	f.store.attachments = map[int64][]store.StoredAttachment{gordonOnlyID: {{ID: 31, FileName: "a.txt",
		ContentType: "text/plain", Size: 2, Bytes: 2}}}
	f.store.contents = map[int64][]byte{31: []byte("hi")}
	r = f.call(ToolGetAttachment, `{"task_id":13,"attachment_id":31}`)
	if r.IsError || len(r.Content) != 2 || !reflect.DeepEqual(r.Content[1], map[string]any{"type": "text", "text": "hi"}) {
		t.Fatalf("%+v", r.Content)
	}
	if msg := f.callError(ToolGetAttachment, `{"task_id":13,"attachment_id":3}`); msg != "task 13 has no attachment 3" {
		t.Fatalf("%q", msg)
	}
}

// TestWritesNamingATaskWithoutVikunja: set_relation to, and
// wait_for_subtasks on, a task without a Vikunja task queue their
// commands naming it by its task key, its Gordon id.
func TestWritesNamingATaskWithoutVikunja(t *testing.T) {
	f, cmds := withCommands(t)
	withGordonOnly(f)
	if r := f.call(ToolSetRelation, `{"kind":"related","other_task_id":13,"request_id":"r1"}`); r.IsError {
		t.Fatalf("set_relation: %s", r.Content)
	}
	if len(cmds.accepted) != 1 || cmds.accepted[0].Relation == nil || cmds.accepted[0].Relation.Other != gordonOnlyID {
		t.Fatalf("commands %+v, want a set-relation naming task key %d", cmds.accepted, gordonOnlyID)
	}
	if r := f.call(ToolWaitSubtasks, `{"task_ids":[13],"request_id":"r2"}`); r.IsError {
		t.Fatalf("wait_for_subtasks: %s", r.Content)
	}
	if len(cmds.accepted) != 2 || !reflect.DeepEqual(cmds.accepted[1].WaitFor, []int64{gordonOnlyID}) {
		t.Fatalf("commands %+v, want a wait naming task key %d", cmds.accepted, gordonOnlyID)
	}
}
