package mcp

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// TestCreateToolsTakeAPriority: create_task, create_subtask and each
// create_subtasks item carry their priority into the command; omitted,
// none.
func TestCreateToolsTakeAPriority(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	createdTask(t, f.call(ToolCreateTask, `{"title":"T","priority":"urgent"}`))
	createdTask(t, f.call(ToolCreateTask, `{"title":"U"}`))
	if len(cmds.accepted) != 2 || cmds.accepted[0].NewTask.Priority != "urgent" || cmds.accepted[1].NewTask.Priority != "" {
		t.Fatalf("create_task commands %+v, want urgent then none", cmds.accepted)
	}
	g, subs := withCommands(t)
	accepted(t, g.call(ToolCreateSubtask, `{"title":"Split","priority":"high"}`))
	accepted(t, g.call(ToolCreateSubtasks, `{"subtasks":[{"title":"A","priority":"low"},{"title":"B"}]}`))
	want := [][]event.CommandNewSubtask{
		{{Title: "Split", Mode: event.SubtaskDo, Priority: "high"}},
		{{Title: "A", Mode: event.SubtaskDo, Priority: "low"}, {Title: "B", Mode: event.SubtaskDo}},
	}
	if len(subs.accepted) != 2 {
		t.Fatalf("subtask commands %+v, want two", subs.accepted)
	}
	for i, w := range want {
		if got := subs.accepted[i].Subtasks.Items; !reflect.DeepEqual(got, w) {
			t.Errorf("command %d items %+v, want %+v", i, got, w)
		}
	}
}

// TestCreateToolsRefuseAPriority: a priority none of the scale's, none
// included (edit_task's clear), is invalid params naming the scale,
// nothing queued.
func TestCreateToolsRefuseAPriority(t *testing.T) {
	for _, c := range []struct{ tool, args, want string }{
		{ToolCreateTask, `{"title":"T","priority":"medium"}`, `priority "medium": must be one of [low normal high urgent]`},
		{ToolCreateTask, `{"title":"T","priority":"none"}`, `priority "none": must be one of [low normal high urgent]`},
		{ToolCreateSubtask, `{"title":"T","priority":"critical"}`, `priority "critical": must be one of [low normal high urgent]`},
		{ToolCreateSubtasks, `{"subtasks":[{"title":"A"},{"title":"B","priority":"top"}]}`,
			`subtask 1: priority "top": must be one of [low normal high urgent]`},
	} {
		f, cmds := withCreateTask(t, false)
		a := f.rpc("tools/call", `{"name":"`+c.tool+`","arguments":`+c.args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != c.want || len(cmds.accepted) != 0 {
			t.Errorf("%s %s: %+v, want invalid params %q", c.tool, c.args, a.Error, c.want)
		}
	}
}

// TestCreateToolSchemasNameThePriorities: each create tool's priority
// lists the scale.
func TestCreateToolSchemasNameThePriorities(t *testing.T) {
	scale := []string{"low", "normal", "high", "urgent"}
	item := subtaskItemSchema["properties"].(map[string]any)
	for name, props := range map[string]map[string]any{
		ToolCreateTask:    createTaskTool.InputSchema["properties"].(map[string]any),
		ToolCreateSubtask: toolNamed(toolList, ToolCreateSubtask).InputSchema["properties"].(map[string]any),
		"subtask item":    item,
	} {
		p, ok := props["priority"].(map[string]any)
		if !ok || !reflect.DeepEqual(p["enum"], scale) {
			t.Errorf("%s priority %v, want the enum %v", name, props["priority"], scale)
		}
	}
}

// TestAskCreateTaskTakesAPriority: an ask's create_task, a standalone
// proposal, carries its priority.
func TestAskCreateTaskTakesAPriority(t *testing.T) {
	f, cmds := withAskCreate(t, route.AgentSubtasks{})
	accepted(t, f.call(ToolCreateTask, `{"title":"T","priority":"normal"}`))
	if len(cmds.accepted) != 1 || cmds.accepted[0].Subtasks.Items[0].Priority != "normal" {
		t.Fatalf("commands %+v, want one item of normal priority", cmds.accepted)
	}
}
