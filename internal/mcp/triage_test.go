package mcp

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

const triageFP = "kelos-agents/TaskSpawner/pr-ready/Error"

// triageRow is Gordon task 20 (Vikunja 2500), an earlier triage task of
// triageFP, done.
var triageRow = store.TaskRow{VikunjaID: 2500, Project: "hollingsworth", Title: "pr-ready fails", Status: store.StatusDone}

// triageFixture is the fixture authenticated as the cluster triage, with
// an inbox, projects gordon and hollingsworth, and request ids r1, r2...
func triageFixture(t *testing.T) (*fixture, *fakeCommands) {
	t.Helper()
	f := newFixture(t)
	f.store.rows[2500] = gordonRow{20, triageRow}
	f.vikunja.labels = map[int64][]string{2500: {"cluster-triage"}, ownTask: {"local"}}
	f.vikunja.descriptions[2500] = "<p>Fingerprint: <code>" + triageFP + "</code></p>"
	cmds := &fakeCommands{}
	k := keyring(t)
	token, err := k.MintIdentity(IdentityClusterTriage)
	if err != nil {
		t.Fatal(err)
	}
	f.token = token
	projects := func(name string) bool { return name == "gordon" || name == "hollingsworth" }
	f.server = New(k, Reads{Store: f.store, Vikunja: f.vikunja, Commands: cmds, Projects: projects}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	n := 0
	f.server.newRequestID = func() string { n++; return "r" + string(rune('0'+n)) }
	return f, cmds
}

func TestTriageIdentitySeesItsOwnTools(t *testing.T) {
	f, _ := triageFixture(t)
	var list struct {
		Tools []tool `json:"tools"`
	}
	if err := json.Unmarshal(f.rpc("tools/list", "").Result, &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
	}
	if !reflect.DeepEqual(names, []string{ToolFindTriageTasks, ToolFileTriageTask, ToolMoveTask}) {
		t.Fatalf("tools %v", names)
	}
	if list.Tools[0].Annotations["readOnlyHint"] != true || list.Tools[1].Annotations["readOnlyHint"] != false ||
		list.Tools[2].Annotations["readOnlyHint"] != false {
		t.Errorf("annotations %v %v %v", list.Tools[0].Annotations, list.Tools[1].Annotations, list.Tools[2].Annotations)
	}
	var init struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(f.rpc("initialize", `{}`).Result, &init); err != nil || init.Instructions != triageInstructions {
		t.Fatalf("instructions %q, %v", init.Instructions, err)
	}
	a := f.rpc("tools/call", `{"name":"get_task","arguments":{}}`)
	if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != "unknown tool: get_task" {
		t.Fatalf("get_task as the triage: %+v", a.Error)
	}
}

// TestTaskTokenSeesNoTriageTools: a task's agent cannot file triage
// tasks.
func TestTaskTokenSeesNoTriageTools(t *testing.T) {
	a := newFixture(t).rpc("tools/call", `{"name":"file_triage_task","arguments":{}}`)
	if a.Error == nil || a.Error.Message != "unknown tool: file_triage_task" {
		t.Fatalf("file_triage_task as a task: %+v", a.Error)
	}
}

func TestFileTriageTaskQueuesACreateTask(t *testing.T) {
	f, cmds := triageFixture(t)
	r := f.call(ToolFileTriageTask, `{"project":"gordon","title":"Worker OOM","description":"Exit 137.\n",`+
		`"fingerprint":"gordon/Deployment/gordon-worker/OOMKilled","related_task_ids":[20]}`)
	var got FiledTask
	if r.IsError || json.Unmarshal(r.StructuredContent, &got) != nil {
		t.Fatalf("result %+v", r)
	}
	if got != (FiledTask{Project: "gordon", RequestID: "r1", Note: filedNote}) {
		t.Errorf("answer %+v", got)
	}
	want := event.Command{Key: "mcp-file_triage_task-r1", Name: event.CommandCreateTask, Project: "gordon",
		NewTask: &event.CommandNewTask{Title: "Worker OOM",
			Description: "Exit 137.\n\nFingerprint: `gordon/Deployment/gordon-worker/OOMKilled`",
			Mode:        event.NewTaskDo,
			Origin:      event.OriginClusterTriage,
			Relations:   []event.CommandRelation{{Kind: event.RelationRelated, Other: 2500}}}}
	if len(cmds.accepted) != 1 || !reflect.DeepEqual(cmds.accepted[0], want) {
		t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
	}
	if f.observed[0] != "file_triage_task/ok" {
		t.Errorf("observed %v", f.observed)
	}
	again := f.call(ToolFileTriageTask, `{"project":"gordon","title":"Worker OOM","fingerprint":"a/B/c/D","request_id":"r1"}`)
	if json.Unmarshal(again.StructuredContent, &got) != nil || !got.Duplicate || got.RequestID != "r1" {
		t.Errorf("repeat %+v, want a duplicate", got)
	}
}

func TestWithFingerprint(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", "Fingerprint: `a/B/c/D`"},
		{"  \n", "Fingerprint: `a/B/c/D`"},
		{"Seen in `a/B/c/D`.", "Seen in `a/B/c/D`."},
		{"Body\n\n", "Body\n\nFingerprint: `a/B/c/D`"},
		// Only a longer fingerprint holding it: the line is appended.
		{"Seen in `a/B/c/DE`.", "Seen in `a/B/c/DE`.\n\nFingerprint: `a/B/c/D`"},
	} {
		if got := withFingerprint(c.in, "a/B/c/D"); got != c.want {
			t.Errorf("withFingerprint(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestHoldsFingerprint: a fingerprint counts only as a whole token, not
// inside a longer fingerprint's namespace or reason.
func TestHoldsFingerprint(t *testing.T) {
	for _, c := range []struct {
		text string
		want bool
	}{
		{"a/B/c/D", true},
		{"<code>a/B/c/D</code>", true},
		{"Fingerprint: `a/B/c/D`", true},
		{"a/B/c/D\nnext", true},
		{"ba/B/c/D", false},
		{"x/a/B/c/D", false},
		{"a/B/c/DE", false},
		{"a/B/c/D-x", false},
		{"a/B/c/D.1", false},
		{"a/B/c/D.", true},
		{"triaged as a/B/c/D. Next", true},
		{"a/B/c/D..", false},
		{"a/B/c/DE then a/B/c/D", true},
		{"", false},
	} {
		if got := holdsFingerprint(c.text, "a/B/c/D"); got != c.want {
			t.Errorf("holdsFingerprint(%q) = %t, want %t", c.text, got, c.want)
		}
	}
}

// TestFileTriageTaskLongestDescription: a description at the limit with
// the longest fingerprint still fits once the fingerprint line is added;
// one byte more is refused before anything is stored.
func TestFileTriageTaskLongestDescription(t *testing.T) {
	f, cmds := triageFixture(t)
	fp := "a/B/c/" + strings.Repeat("x", MaxFingerprintLength-len("a/B/c/"))
	args := func(n int, id string) string {
		return `{"project":"gordon","title":"T","fingerprint":"` + fp + `","request_id":"` + id +
			`","description":"` + strings.Repeat("d", n) + `"}`
	}
	if r := f.call(ToolFileTriageTask, args(MaxTriageDescription, "long")); r.IsError || len(cmds.accepted) != 1 {
		t.Fatalf("description at the limit: %+v, accepted %d", r, len(cmds.accepted))
	}
	if got := len(cmds.accepted[0].NewTask.Description); got != event.MaxSubtaskDescText {
		t.Errorf("stored description is %d bytes, want %d", got, event.MaxSubtaskDescText)
	}
	a := f.rpc("tools/call", `{"name":"file_triage_task","arguments":`+args(MaxTriageDescription+1, "over")+`}`)
	want := "description is over 15855 bytes (room is kept for the fingerprint line)"
	if a.Error == nil || a.Error.Code != codeInvalidParams || !strings.Contains(a.Error.Message, want) {
		t.Errorf("description over the limit: %+v, want invalid params %q", a.Error, want)
	}
	if len(cmds.accepted) != 1 {
		t.Errorf("accepted %d, want 1", len(cmds.accepted))
	}
}

func TestFileTriageTaskRefusals(t *testing.T) {
	f, cmds := triageFixture(t)
	f.store.rows[2600] = gordonRow{21, store.TaskRow{Project: "gordon", Title: "no Vikunja task"}}
	for _, c := range []struct{ args, want, result string }{
		{`{"project":"nowhere","title":"T","fingerprint":"a/B/c/D"}`, `project "nowhere" is not configured in Gordon`, ResultNotFound},
		// 7 is a task, not a triage task; 99 does not exist; 21 has no Vikunja task.
		{`{"project":"gordon","title":"T","fingerprint":"a/B/c/D","related_task_ids":[7]}`, "task 7 is no cluster triage task", ResultRefused},
		{`{"project":"gordon","title":"T","fingerprint":"a/B/c/D","related_task_ids":[99]}`, "task 99 is no cluster triage task", ResultRefused},
		{`{"project":"gordon","title":"T","fingerprint":"a/B/c/D","related_task_ids":[21]}`, "task 21 is no cluster triage task", ResultRefused},
		{`{"project":"gordon","title":"","fingerprint":"a/B/c/D"}`, "", ResultInvalid},
	} {
		if c.result == ResultInvalid {
			if a := f.rpc("tools/call", `{"name":"file_triage_task","arguments":`+c.args+`}`); a.Error == nil || a.Error.Code != codeInvalidParams {
				t.Errorf("%s: %+v, want invalid params", c.args, a)
			}
			continue
		}
		if got := f.callError(ToolFileTriageTask, c.args); got != c.want {
			t.Errorf("%s: %q, want %q", c.args, got, c.want)
		}
		if last := f.observed[len(f.observed)-1]; last != "file_triage_task/"+c.result {
			t.Errorf("%s: observed %s, want %s", c.args, last, c.result)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Fatalf("accepted %+v", cmds.accepted)
	}
}

func TestFileTriageTaskRefusesBadArguments(t *testing.T) {
	f, _ := triageFixture(t)
	related := "[1,2,3,4,5,6,7,8,9]"
	for _, c := range []struct{ args, want string }{
		{`{"project":"gordon","title":"T","fingerprint":"a/B/c"}`, "fingerprint must be"},
		{`{"project":"gordon","title":"T","fingerprint":"a/B/c/D E"}`, "fingerprint must be"},
		{`{"project":"gordon","title":"T","fingerprint":"a/B/c/` + strings.Repeat("x", MaxFingerprintLength) + `"}`, "fingerprint must be"},
		{`{"project":"gordon","title":"T","fingerprint":"a/B/c/D","related_task_ids":` + related + `}`, "related_task_ids takes at most 8 tasks"},
		{`{"project":"gordon","title":"T","fingerprint":"a/B/c/D","request_id":"a b"}`, "request_id must be"},
		{`{"project":"gordon","title":"T","fingerprint":"a/B/c/D","task_id":7}`, "unknown field"},
	} {
		a := f.rpc("tools/call", `{"name":"file_triage_task","arguments":`+c.args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || !strings.Contains(a.Error.Message, c.want) {
			t.Errorf("%s: %+v, want invalid params %q", c.args, a.Error, c.want)
		}
	}
}

func TestFileTriageTaskLimitAndFailures(t *testing.T) {
	f, cmds := triageFixture(t)
	cmds.err = store.ErrAgentCommandLimit
	args := `{"project":"gordon","title":"T","fingerprint":"a/B/c/D"}`
	if got := f.callError(ToolFileTriageTask, args); got != "the cluster triage reached its limit of 20 filed tasks per 1h0m0s, retry later" {
		t.Errorf("limit: %q", got)
	}
	cmds.err = errors.New("db down")
	if got := f.callError(ToolFileTriageTask, args); got != "inbox unavailable, retry later" {
		t.Errorf("inbox: %q", got)
	}
	cmds.err = nil
	f.vikunja.err = &upstream.Error{Class: upstream.Unavailable}
	if got := f.callError(ToolFileTriageTask, `{"project":"gordon","title":"T","fingerprint":"a/B/c/D","related_task_ids":[20]}`); got != "task unavailable, retry later" {
		t.Errorf("Vikunja: %q", got)
	}
	f.vikunja.err = &upstream.Error{Class: upstream.NotFound}
	if got := f.callError(ToolFileTriageTask, `{"project":"gordon","title":"T","fingerprint":"a/B/c/D","related_task_ids":[20]}`); got != "task 20 is no cluster triage task" {
		t.Errorf("deleted in Vikunja: %q", got)
	}
	f.vikunja.err = nil
	f.store.idErr = map[int64]error{20: errors.New("db down")}
	if got := f.callError(ToolFileTriageTask, `{"project":"gordon","title":"T","fingerprint":"a/B/c/D","related_task_ids":[20]}`); got != "task row unavailable, retry later" {
		t.Errorf("row: %q", got)
	}
}

func TestTriageToolsUnavailableWithoutInboxOrProjects(t *testing.T) {
	for name, reads := range map[string]Reads{
		"no inbox":    {Projects: func(string) bool { return true }},
		"no projects": {Commands: &fakeCommands{}},
	} {
		f, _ := triageFixture(t)
		reads.Store, reads.Vikunja = f.store, f.vikunja
		f.server.reads = reads
		for _, tool := range []string{ToolFileTriageTask, ToolFindTriageTasks} {
			if got := f.callError(tool, `{"fingerprint":"a/B/c/D"}`); got != "triage tools unavailable here" {
				t.Errorf("%s, %s: %q", name, tool, got)
			}
		}
	}
}

// TestFindTriageTasks: the search keeps the labelled tasks holding the
// fingerprint, oldest first, with the Gordon row's id and status when
// the task sync mirrored it.
func TestFindTriageTasks(t *testing.T) {
	f, _ := triageFixture(t)
	fp := "<code>" + triageFP + "</code>"
	f.vikunja.tasks = []event.Task{
		{ID: 2700, Title: "new, not mirrored", Description: fp, Labels: []string{"cluster-triage"}},
		{ID: 2500, Title: "pr-ready fails", Description: fp, Done: true, Labels: []string{"cluster-triage"}},
		{ID: 2501, Title: "unlabelled", Description: fp},
		{ID: 2502, Title: "other fingerprint", Description: "kelos-agents/TaskSpawner/pr-ready/OOMKilled",
			Labels: []string{"cluster-triage"}},
		{ID: 2503, Title: "longer reason", Description: "<code>" + triageFP + "Again</code>",
			Labels: []string{"cluster-triage"}},
		{ID: 2504, Title: "longer namespace", Description: "<code>old-" + triageFP + "</code>",
			Labels: []string{"cluster-triage"}},
	}
	r := f.call(ToolFindTriageTasks, `{"fingerprint":"`+triageFP+`"}`)
	var got TriageMatches
	if r.IsError || json.Unmarshal(r.StructuredContent, &got) != nil {
		t.Fatalf("result %+v", r)
	}
	want := TriageMatches{Fingerprint: triageFP, Tasks: []TriageTask{
		{TaskID: 20, Project: "hollingsworth", Title: "pr-ready fails", Done: true, Status: "done"},
		{Title: "new, not mirrored"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("matches %+v, want %+v", got, want)
	}
	if f.vikunja.searched != [2]string{triageFP, "done = false || done = true"} {
		t.Errorf("searched %v", f.vikunja.searched)
	}
}

func TestFindTriageTasksKeepsTheNewest(t *testing.T) {
	f, _ := triageFixture(t)
	for i := range MaxTriageMatches + 2 {
		f.vikunja.tasks = append(f.vikunja.tasks, event.Task{ID: int64(3000 + i), Title: "t", Description: "a/B/c/D",
			Labels: []string{"cluster-triage"}})
	}
	var got TriageMatches
	if err := json.Unmarshal(f.call(ToolFindTriageTasks, `{"fingerprint":"a/B/c/D"}`).StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Tasks) != MaxTriageMatches {
		t.Fatalf("%d matches, want %d", len(got.Tasks), MaxTriageMatches)
	}
	f.store.rows[3002] = gordonRow{40, store.TaskRow{VikunjaID: 3002, Title: "t"}}
	if err := json.Unmarshal(f.call(ToolFindTriageTasks, `{"fingerprint":"a/B/c/D"}`).StructuredContent, &got); err != nil {
		t.Fatal(err)
	}
	if got.Tasks[0].TaskID != 40 {
		t.Fatalf("first match %+v, want task 3002 (Gordon 40): the two oldest dropped", got.Tasks[0])
	}
}

func TestFindTriageTasksFailures(t *testing.T) {
	f, _ := triageFixture(t)
	a := f.rpc("tools/call", `{"name":"find_triage_tasks","arguments":{"fingerprint":"no slash"}}`)
	if a.Error == nil || a.Error.Code != codeInvalidParams || !strings.Contains(a.Error.Message, "fingerprint must be") {
		t.Errorf("bad fingerprint: %+v", a.Error)
	}
	f.vikunja.err = &upstream.Error{Class: upstream.Unavailable}
	if got := f.callError(ToolFindTriageTasks, `{"fingerprint":"a/B/c/D"}`); got != "task search unavailable, retry later" {
		t.Errorf("Vikunja: %q", got)
	}
	f.vikunja.err = nil
	f.vikunja.tasks = []event.Task{{ID: 2500, Description: "a/B/c/D", Labels: []string{"cluster-triage"}}}
	f.store.err = errors.New("db down")
	if got := f.callError(ToolFindTriageTasks, `{"fingerprint":"a/B/c/D"}`); got != "task row unavailable, retry later" {
		t.Errorf("row: %q", got)
	}
}
