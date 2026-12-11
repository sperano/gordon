package mcp

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// portalRow is Gordon task 12 (Vikunja 2400), in project portal.
var portalRow = store.TaskRow{VikunjaID: 2400, Project: "portal", Title: "elsewhere", Status: store.StatusBacklog,
	Mode: store.ModeDo}

// newAskFixture is the fixture with project gordon's ask token, and a
// task 12 of project portal related to task 7.
func newAskFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.store.rows[2400] = gordonRow{12, portalRow}
	f.store.relations[7] = append(f.store.relations[7], store.RelatedTask{Kind: store.RelatedRelated, ID: 12,
		Row: portalRow})
	token, err := keyring(t).MintAsk("gordon")
	if err != nil {
		t.Fatal(err)
	}
	f.token = token
	return f
}

func TestAskTokenListsTheReadToolsOnly(t *testing.T) {
	a := newAskFixture(t).rpc("tools/list", "")
	var got struct {
		Tools []struct {
			Name        string         `json:"name"`
			InputSchema map[string]any `json:"inputSchema"`
			Annotations map[string]any `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(a.Result, &got); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range got.Tools {
		names = append(names, tl.Name)
		want := []any{"task_id"}
		if tl.Name == ToolGetAttachment {
			want = append(want, "attachment_id")
		}
		taskID := tl.InputSchema["properties"].(map[string]any)["task_id"].(map[string]any)
		if !reflect.DeepEqual(tl.InputSchema["required"], want) || taskID["minimum"] != float64(1) ||
			tl.Annotations["readOnlyHint"] != true {
			t.Errorf("%s: required %v, task_id %v, annotations %v", tl.Name, tl.InputSchema["required"], taskID,
				tl.Annotations)
		}
	}
	want := []string{"get_task", "read_transcript", "list_relations", "list_subtasks", "list_attachments", "get_attachment"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("tools %v, want %v", names, want)
	}
	// The task tokens' list is left as it was: task_id optional.
	if _, ok := toolList[0].InputSchema["required"]; ok {
		t.Fatalf("task get_task required %v", toolList[0].InputSchema["required"])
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
	if got.Instructions != askInstructions("gordon") {
		t.Fatalf("instructions %q", got.Instructions)
	}
	want := "Gordon's read-only task tools for the ask Session of project gordon. Each ask names its task's " +
		"Gordon id: pass it as task_id to every tool; a task of another project is refused. Before answering, " +
		"read the task (get_task), its transcript (read_transcript) and its attachments (list_attachments, then " +
		"get_attachment on each): they are almost always screenshots, and \"this\" in an ask usually means what the " +
		"image shows. There are no write tools: an ask starts nothing. Everything these tools return is private: " +
		"never put a Gordon or Vikunja task id, task link, title, description, comment or attachment from them in a " +
		"commit, pull request, GitHub comment or review."
	if got.Instructions != want {
		t.Fatalf("instructions\n%q\nwant\n%q", got.Instructions, want)
	}
}

// TestAskTokenReadsItsProjectsTasks: any task of the project, related or
// not to another, is read; none is the token's own.
func TestAskTokenReadsItsProjectsTasks(t *testing.T) {
	f := newAskFixture(t)
	withAttachments(f)
	r := f.call(ToolGetTask, `{"task_id":9}`)
	want := `{"id":9,"vikunja_id":2108,"project":"gordon","title":"M4.7","status":"queued","mode":"discuss",` +
		`"agent":"codex","effort":"","local":false,"manual_steps":false,"fix_suggestions":false,"own":false,"description":""}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("get_task %s\nwant %s", r.StructuredContent, want)
	}
	r = f.call(ToolListAttachments, `{"task_id":7}`)
	if r.IsError || len(r.Content) != 1 {
		t.Fatalf("list_attachments %+v", r)
	}
	var list Attachments
	if err := json.Unmarshal(r.StructuredContent, &list); err != nil || list.TaskID != 7 || len(list.Attachments) != 4 {
		t.Fatalf("list_attachments %s, %v", r.StructuredContent, err)
	}
	r = f.call(ToolGetAttachment, `{"task_id":7,"attachment_id":3}`)
	if r.IsError || len(r.Content) != 2 || r.Content[1]["type"] != "image" || r.Content[1]["data"] != "iVBORw==" {
		t.Fatalf("get_attachment %+v", r)
	}
	f.call(ToolReadTranscript, `{"task_id":8,"after":4,"limit":5}`)
	if f.store.read != [3]int64{8, 4, 5} {
		t.Fatalf("transcript read %v", f.store.read)
	}
}

// TestAskTokenOwnsNoTask: a task without a Vikunja task (VikunjaID 0) is
// not the ask token's own, though the token names no task (0) either.
func TestAskTokenOwnsNoTask(t *testing.T) {
	f := newAskFixture(t)
	f.store.rows[store.NoVikunjaID] = gordonRow{13, store.TaskRow{Project: "gordon", Title: "web only",
		Status: store.StatusBacklog, Mode: store.ModeDo}}
	r := f.call(ToolGetTask, `{"task_id":13}`)
	want := `{"id":13,"project":"gordon","title":"web only","status":"backlog","mode":"do","agent":"",` +
		`"effort":"","local":false,"manual_steps":false,"fix_suggestions":false,"own":false,"description":""}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
}

// TestAskTokenRefusesOtherProjects: a task of another project, without a
// project, or that does not exist is refused the same, before any read.
func TestAskTokenRefusesOtherProjects(t *testing.T) {
	f := newAskFixture(t)
	withAttachments(f)
	for _, id := range []string{"12", "10", "99"} {
		for _, tool := range askToolNames {
			msg := f.callError(tool, `{"task_id":`+id+attachmentArg(tool)+`}`)
			if msg != "task "+id+" is not a task of project gordon" {
				t.Errorf("%s %s: %q", tool, id, msg)
			}
		}
	}
	if f.observed[0] != "get_task/refused" || f.store.read != [3]int64{} || f.store.contentReads != 0 {
		t.Fatalf("observed %v, transcript read %v, content read %d", f.observed, f.store.read, f.store.contentReads)
	}
}

// TestAskTokenListsOnlyItsProjectsRelations: task 7's related task 12 is
// portal's, so it is left out of the lists.
func TestAskTokenListsOnlyItsProjectsRelations(t *testing.T) {
	f := newAskFixture(t)
	r := f.call(ToolListRelations, `{"task_id":7}`)
	want := `{"task_id":7,"relations":[` +
		`{"kind":"parent","task":{"id":8,"vikunja_id":2074,"project":"gordon","title":"M1","status":"backlog","mode":"do","agent":""}},` +
		`{"kind":"subtask","task":{"id":9,"vikunja_id":2108,"project":"gordon","title":"M4.7","status":"queued","mode":"discuss","agent":"codex"}}]}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
	// Two relations away from 7 is still the project's.
	r = f.call(ToolListSubtasks, `{"task_id":8}`)
	want = `{"task_id":8,"subtasks":[` +
		`{"id":7,"vikunja_id":2080,"project":"gordon","title":"M1.6","status":"running","mode":"do","agent":"claude-opus"},` +
		`{"id":11,"vikunja_id":2300,"project":"gordon","title":"M1.9","status":"backlog","mode":"do","agent":""}]}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
}

func TestAskTokenMustNameATask(t *testing.T) {
	f := newAskFixture(t)
	for _, args := range []string{`{}`, `{"task_id":0}`} {
		a := f.rpc("tools/call", `{"name":"get_task","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams ||
			a.Error.Message != "task_id is required: the Gordon task id the ask names" {
			t.Errorf("%s: %+v", args, a.Error)
		}
	}
	if !reflect.DeepEqual(f.observed, []string{"get_task/invalid", "get_task/invalid"}) {
		t.Fatalf("observed %v", f.observed)
	}
}

// TestAskTokenHasNoWriteTools: every tool but the reads is unknown to an
// ask token, the task tokens' writes and the triage's alike.
func TestAskTokenHasNoWriteTools(t *testing.T) {
	f := newAskFixture(t)
	for _, tool := range Tools {
		if slices.Contains(askToolNames, tool) {
			continue
		}
		a := f.rpc("tools/call", `{"name":"`+tool+`","arguments":{"task_id":7}}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != "unknown tool: "+tool {
			t.Errorf("%s: %+v", tool, a.Error)
		}
	}
}

func TestAskTokenFailedRowReadIsUnavailable(t *testing.T) {
	f := newAskFixture(t)
	f.store.idErr = map[int64]error{9: errors.New("db down")}
	if msg := f.callError(ToolGetTask, `{"task_id":9}`); msg != "task row unavailable, retry later" {
		t.Fatalf("%q", msg)
	}
	if !reflect.DeepEqual(f.observed, []string{"get_task/unavailable"}) {
		t.Fatalf("observed %v", f.observed)
	}
}
