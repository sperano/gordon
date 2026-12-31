package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// descriptionWrite is one EditTaskDescription call.
type descriptionWrite struct {
	id       int64
	text, by string
}

// fakeEditor records the edits and answers as the store does: changed
// unless the text is the task's current one, ErrTaskArchived for an
// archived task (archived), err for every call when set.
type fakeEditor struct {
	writes   []descriptionWrite
	current  map[int64]string
	archived map[int64]bool
	err      error
}

func (f *fakeEditor) EditTaskDescription(_ context.Context, id int64, text, by string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if f.archived[id] {
		return false, store.ErrTaskArchived
	}
	f.writes = append(f.writes, descriptionWrite{id, text, by})
	if cur, ok := f.current[id]; ok && cur == text {
		return false, nil
	}
	if f.current == nil {
		f.current = map[int64]string{}
	}
	f.current[id] = text
	return true, nil
}

// descriptionFixture is the fixture with a description editor and an
// ask token naming its agent.
func descriptionFixture(t *testing.T) (*fixture, *fakeEditor) {
	t.Helper()
	f := newFixture(t)
	ed := &fakeEditor{}
	f.server = New(keyring(t), Reads{Store: f.store, Asks: liveAsks(), Descriptions: ed}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	f.token = askAsToken(t)
	return f, ed
}

// edited decodes a successful edit_description answer.
func edited(t *testing.T, r toolResult) DescriptionEdit {
	t.Helper()
	if r.IsError {
		t.Fatalf("error %+v", r.Content)
	}
	var e DescriptionEdit
	if err := json.Unmarshal(r.StructuredContent, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// TestEditDescriptionWritesAsTheAsksAgent: the edit writes the asked
// task's description at once, its editor the ask's agent; the same text
// again is unchanged, and an empty one is written.
func TestEditDescriptionWritesAsTheAsksAgent(t *testing.T) {
	f, ed := descriptionFixture(t)
	if e := edited(t, f.call(ToolEditDescription, `{"description":"New *spec*"}`)); e != (DescriptionEdit{TaskID: 7, Changed: true}) {
		t.Errorf("first edit: %+v", e)
	}
	if e := edited(t, f.call(ToolEditDescription, `{"description":"New *spec*"}`)); e != (DescriptionEdit{TaskID: 7}) {
		t.Errorf("same text: %+v, want unchanged", e)
	}
	if e := edited(t, f.call(ToolEditDescription, `{"description":""}`)); e != (DescriptionEdit{TaskID: 7, Changed: true}) {
		t.Errorf("empty: %+v", e)
	}
	want := []descriptionWrite{{7, "New *spec*", askAgent}, {7, "New *spec*", askAgent}, {7, "", askAgent}}
	if !reflect.DeepEqual(ed.writes, want) {
		t.Errorf("writes %+v, want %+v", ed.writes, want)
	}
}

// TestEditDescriptionReachesAnyTask: a related task, an unrelated one
// and one two relations away are edited; a missing task is refused as not
// found.
func TestEditDescriptionReachesAnyTask(t *testing.T) {
	f, ed := descriptionFixture(t)
	var want []descriptionWrite
	for _, id := range []int64{8, 10, 11} {
		args := `{"task_id":` + strconv.FormatInt(id, 10) + `,"description":"x"}`
		if e := edited(t, f.call(ToolEditDescription, args)); e.TaskID != id {
			t.Errorf("answer %+v, want task %d", e, id)
		}
		want = append(want, descriptionWrite{id, "x", askAgent})
	}
	if got := f.callError(ToolEditDescription, `{"task_id":99,"description":"x"}`); got != "task 99 not found" {
		t.Errorf("task 99: %q, want task 99 not found", got)
	}
	if !reflect.DeepEqual(ed.writes, want) {
		t.Errorf("writes %+v, want %+v", ed.writes, want)
	}
}

// TestEditDescriptionRefusals: an archived task and a planned or started
// one are refused, a task gone
// meanwhile is not found and a failed write is unavailable.
func TestEditDescriptionRefusals(t *testing.T) {
	cases := []struct {
		name   string
		set    func(*fakeEditor)
		want   string
		result string
	}{
		{"archived", func(e *fakeEditor) { e.archived = map[int64]bool{7: true} },
			"task 7 is archived (read-only): its description is not edited", ResultRefused},
		{"locked", func(e *fakeEditor) { e.err = store.ErrDescriptionLocked },
			"task 7 is planned or started: its description is locked", ResultRefused},
		{"gone", func(e *fakeEditor) { e.err = store.ErrNoTask }, "task 7 not found", ResultNotFound},
		{"failed", func(e *fakeEditor) { e.err = errors.New("pool closed") },
			"task description unavailable, retry later", ResultUnavailable},
	}
	for _, c := range cases {
		f, ed := descriptionFixture(t)
		c.set(ed)
		if got := f.callError(ToolEditDescription, `{"description":"x"}`); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if got := f.observed[len(f.observed)-1]; got != ToolEditDescription+"/"+c.result {
			t.Errorf("%s: observed %q, want result %s", c.name, got, c.result)
		}
	}
}

// TestEditDescriptionRefusesBadArguments: a missing, oversized or NUL
// description and a request_id (the edit is no queued command) are
// refused before anything is written.
func TestEditDescriptionRefusesBadArguments(t *testing.T) {
	long := strings.Repeat("d", event.MaxSubtaskDescText+1)
	cases := []struct{ args, want string }{
		{`{}`, "description is required"},
		{`{"description":"` + long + `"}`, "description is over " + strconv.Itoa(event.MaxSubtaskDescText) + " bytes"},
		{`{"description":"a\u0000b"}`, "description must be UTF-8 text without NUL"},
		{`{"description":"x","request_id":"r"}`, `invalid arguments: json: unknown field "request_id"`},
	}
	for _, c := range cases {
		f, ed := descriptionFixture(t)
		a := f.rpc("tools/call", `{"name":"edit_description","arguments":`+c.args+`}`)
		if a.Error == nil || a.Error.Message != c.want {
			t.Errorf("%.40s: %+v, want %q", c.args, a.Error, c.want)
		}
		if len(ed.writes) != 0 {
			t.Errorf("%.40s: writes %+v, want none", c.args, ed.writes)
		}
	}
}

// TestEditDescriptionNeedsAnAskNamingItsAgent: an ask token without its
// agent is refused, a run's task token does not reach the tool, and a
// server without an editor answers unavailable.
func TestEditDescriptionNeedsAnAskNamingItsAgent(t *testing.T) {
	f, ed := descriptionFixture(t)
	k := keyring(t)
	f.token = askToken(t, ownTask)
	if got := f.callError(ToolEditDescription, `{"description":"x"}`); got != errNotAsk {
		t.Errorf("ask without agent: %q, want %q", got, errNotAsk)
	}
	f.token = k.Mint(ownTask)
	if a := f.rpc("tools/call", `{"name":"edit_description","arguments":{"description":"x"}}`); a.Error == nil ||
		a.Error.Message != "unknown tool: edit_description" {
		t.Errorf("task token: %+v, want unknown tool", a)
	}
	if len(ed.writes) != 0 {
		t.Errorf("writes %+v, want none", ed.writes)
	}
	bare := newFixture(t)
	bare.token = askAsToken(t)
	if got, want := bare.callError(ToolEditDescription, `{"description":"x"}`), "description edits unavailable here"; got != want {
		t.Errorf("without editor: %q, want %q", got, want)
	}
}

// TestEditDescriptionDefinition: it takes task_id and the description
// (required), no request_id, and says it is written at once.
func TestEditDescriptionDefinition(t *testing.T) {
	tl := toolNamed(askToolList, ToolEditDescription)
	props := tl.InputSchema["properties"].(map[string]any)
	if len(props) != 2 || props["task_id"] == nil || props["description"] == nil {
		t.Errorf("properties %v", props)
	}
	if got := tl.InputSchema["required"]; !reflect.DeepEqual(got, []string{"description"}) {
		t.Errorf("required %v", got)
	}
	if tl.Annotations["destructiveHint"] != true || tl.Annotations["idempotentHint"] != true {
		t.Errorf("annotations %v", tl.Annotations)
	}
	for _, want := range []string{"Written at once, not queued", "An archived task is refused, and so is one " +
		"planned (a plan proposed or asked for) or out of the backlog"} {
		if !strings.Contains(tl.Description, want) {
			t.Errorf("description %q, want %q in it", tl.Description, want)
		}
	}
}
