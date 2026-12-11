package mcp

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

// newAskFixture is the fixture with own task 2080's ask token.
func newAskFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.token = keyring(t).MintAsk(ownTask)
	return f
}

func TestAskTokenListsTheReadToolsOnly(t *testing.T) {
	a := newAskFixture(t).rpc("tools/list", "")
	var got struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(a.Result, &got); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range got.Tools {
		names = append(names, tl.Name)
		if tl.Annotations["readOnlyHint"] != true {
			t.Errorf("%s: annotations %v", tl.Name, tl.Annotations)
		}
	}
	want := []string{"get_task", "read_transcript", "list_relations", "list_subtasks", "list_attachments", "get_attachment",
		"github_rate_limits"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("tools %v, want %v", names, want)
	}
}

func TestAskTokenInitializeGivesItsInstructions(t *testing.T) {
	a := newAskFixture(t).rpc("initialize", `{"protocolVersion":"2025-06-18"}`)
	var got struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(a.Result, &got); err != nil {
		t.Fatal(err)
	}
	want := "Gordon's read-only task tools for an ask on a task. Without task_id a tool reads the " +
		"asked task; task_id (a Gordon task id) may name a task directly related to it (parent, subtask, blocked_by, " +
		"blocking, related). Before answering, read the task (get_task), its transcript (read_transcript) and its " +
		"attachments (list_attachments, then get_attachment on each): they are almost always screenshots, and " +
		"\"this\" in an ask usually means what the image shows. There are no write tools: an ask starts nothing. " +
		"Everything these tools return is private: never put a Gordon or Vikunja task id, task link, title, " +
		"description, comment or attachment from them in a commit, pull request, GitHub comment or review."
	if got.Instructions != want {
		t.Fatalf("instructions\n%q\nwant\n%q", got.Instructions, want)
	}
}

// TestAskTokenReadsTheAskedTaskAndItsRelations: the asked task (by
// default or by its Gordon id) and a task related to it are read, its
// attachment's image included.
func TestAskTokenReadsTheAskedTaskAndItsRelations(t *testing.T) {
	f := newAskFixture(t)
	withAttachments(f)
	for _, args := range []string{`{}`, `{"task_id":7}`} {
		var task Task
		r := f.call(ToolGetTask, args)
		if err := json.Unmarshal(r.StructuredContent, &task); r.IsError || err != nil || task.ID != 7 || !task.Own ||
			task.Description != "<p>Tools</p>" {
			t.Fatalf("get_task %s: %s, %v", args, r.StructuredContent, err)
		}
	}
	var parent Task
	r := f.call(ToolGetTask, `{"task_id":8}`)
	if err := json.Unmarshal(r.StructuredContent, &parent); r.IsError || err != nil || parent.ID != 8 || parent.Own {
		t.Fatalf("related get_task: %s, %v", r.StructuredContent, err)
	}
	r = f.call(ToolGetAttachment, `{"attachment_id":3}`)
	if r.IsError || len(r.Content) != 2 || r.Content[1]["type"] != "image" || r.Content[1]["data"] != "iVBORw==" {
		t.Fatalf("get_attachment %+v", r)
	}
	f.store.transcript = transcriptEntries(7)
	r = f.call(ToolReadTranscript, `{"task_id":9,"after":4,"limit":5}`)
	var transcript Transcript
	if err := json.Unmarshal(r.StructuredContent, &transcript); r.IsError || err != nil || transcript.TaskID != 9 ||
		len(transcript.Entries) != 3 || transcript.Entries[0].ID != 5 || transcript.Entries[2].ID != 7 ||
		f.store.read != [3]int64{9, 4, 5} {
		t.Fatalf("read_transcript %s, %v, read %v", r.StructuredContent, err, f.store.read)
	}
}

// TestAskTokenRefusesTasksOutsideTheScope: an unrelated task, one two
// relations away and a missing one are refused like a task token's.
func TestAskTokenRefusesTasksOutsideTheScope(t *testing.T) {
	f := newAskFixture(t)
	withAttachments(f)
	for _, id := range []string{"10", "11", "99"} {
		for _, tool := range askToolNames {
			if tool == ToolGitHubRateLimits {
				continue // it names no task
			}
			msg := f.callError(tool, `{"task_id":`+id+attachmentArg(tool)+`}`)
			if msg != "task "+id+" is neither your task nor directly related to it" {
				t.Errorf("%s %s: %q", tool, id, msg)
			}
		}
	}
	if f.store.read != [3]int64{} || f.store.contentReads != 0 {
		t.Fatalf("transcript read %v, content read %d", f.store.read, f.store.contentReads)
	}
}

// TestAskTokenHasNoWriteTools: every tool but the reads (the writes, the
// steps tools, the triage's) is unknown to an ask token.
func TestAskTokenHasNoWriteTools(t *testing.T) {
	f := newAskFixture(t)
	for _, name := range Tools {
		if slices.Contains(askToolNames, name) {
			continue
		}
		a := f.rpc("tools/call", `{"name":"`+name+`","arguments":{}}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != "unknown tool: "+name {
			t.Errorf("%s: %+v", name, a.Error)
		}
	}
}
