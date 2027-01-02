package mcp

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestCreateTaskRelation: relation sets how the new task stands to the
// caller's task, in the create-task itself, and the answer's note says
// it; omitted, the task is related.
func TestCreateTaskRelation(t *testing.T) {
	cases := []struct {
		name, relation string
		kind           event.RelationKind
		note           string
	}{
		{"omitted", "", event.RelationRelated, relatedTaskNote},
		{"related", `,"relation":"related"`, event.RelationRelated, relatedTaskNote},
		{"blocked_by", `,"relation":"blocked_by"`, event.RelationBlockedBy, "Queued: Gordon creates the task in " +
			"the project's backlog shortly, blocked by your task (it waits for yours to be done); it starts only " +
			"when the owner starts it or asks for its start (start_task). It appears in list_relations once created."},
		{"blocking", `,"relation":"blocking"`, event.RelationBlocking, "Queued: Gordon creates the task in " +
			"the project's backlog shortly, blocking your task (yours waits for it to be done); it starts only " +
			"when the owner starts it or asks for its start (start_task). It appears in list_relations once created."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, cmds := withCreateTask(t, false)
			got := createdTask(t, f.call(ToolCreateTask, `{"title":"Follow-up"`+c.relation+`}`))
			if got != (CreatedTask{Project: "gordon", RequestID: "r1", Note: c.note}) {
				t.Errorf("answer %+v", got)
			}
			want := []event.Command{{Key: "mcp-create_task-7-r1", Name: event.CommandCreateTask, Project: "gordon",
				NewTask: &event.CommandNewTask{Title: "Follow-up", Mode: event.NewTaskDo,
					Relations: []event.CommandRelation{{Kind: c.kind, Other: ownTask}}}}}
			if !reflect.DeepEqual(cmds.accepted, want) {
				t.Fatalf("accepted %+v, want %+v", cmds.accepted, want)
			}
		})
	}
}

// TestCreateTaskRefusesAnUnknownRelation: a relation create_task does
// not take (a parent or subtask included) is refused as invalid params
// naming the ones it does, and nothing is queued.
func TestCreateTaskRefusesAnUnknownRelation(t *testing.T) {
	f, cmds := withCreateTask(t, false)
	for relation, want := range map[string]string{
		"parent":  `relation "parent" is not one of [related blocked_by blocking]`,
		"subtask": `relation "subtask" is not one of [related blocked_by blocking]`,
		"blocked": `relation "blocked" is not one of [related blocked_by blocking]`,
	} {
		a := f.rpc("tools/call", `{"name":"create_task","arguments":{"title":"T","relation":"`+relation+`"}}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != want {
			t.Errorf("%s: %+v, want %q", relation, a.Error, want)
		}
	}
	if len(cmds.accepted) != 0 {
		t.Fatalf("accepted %+v, want none", cmds.accepted)
	}
}

// TestCreateTaskRelationSchema: the schema offers relation with its
// three values, optional.
func TestCreateTaskRelationSchema(t *testing.T) {
	tl := toolNamed(toolList, ToolCreateTask)
	prop, ok := tl.InputSchema["properties"].(map[string]any)["relation"].(map[string]any)
	if !ok {
		t.Fatal("create_task offers no relation")
	}
	want := []event.RelationKind{event.RelationRelated, event.RelationBlockedBy, event.RelationBlocking}
	if !reflect.DeepEqual(prop["enum"], want) || prop["type"] != "string" {
		t.Errorf("relation %v, want a string of %v", prop, want)
	}
	if got := tl.InputSchema["required"]; !reflect.DeepEqual(got, []string{"title"}) {
		t.Errorf("required %#v, want [title]", got)
	}
}

// TestAskCreateTaskRelation: an ask token's create_task takes relation
// too, relating the new task to the asked task as it says.
func TestAskCreateTaskRelation(t *testing.T) {
	f, cmds := withAskCommands(t)
	createdTask(t, f.call(ToolCreateTask, `{"title":"After the fix","relation":"blocked_by"}`))
	if len(cmds.accepted) != 1 || !reflect.DeepEqual(cmds.accepted[0].NewTask.Relations,
		[]event.CommandRelation{{Kind: event.RelationBlockedBy, Other: ownTask}}) {
		t.Fatalf("accepted %+v, want one task blocked by the asked task", cmds.accepted)
	}
	if msg := f.rpc("tools/call", `{"name":"create_task","arguments":{"title":"T","relation":"parent"}}`).Error; msg == nil ||
		msg.Message != `relation "parent" is not one of [related blocked_by blocking]` {
		t.Errorf("unknown relation: %+v", msg)
	}
}

// TestWorkstationCreateTaskRelation: a workstation agent's create_task
// relates the task to its task_id as relation says, and refuses a
// relation without task_id, which relates the task to none.
func TestWorkstationCreateTaskRelation(t *testing.T) {
	f, cmds := workstationFixture(t)
	createdTask(t, f.call(ToolCreateTask, `{"task_id":7,"title":"Follow-up","relation":"blocking"}`))
	if len(cmds.accepted) != 1 || !reflect.DeepEqual(cmds.accepted[0].NewTask.Relations,
		[]event.CommandRelation{{Kind: event.RelationBlocking, Other: ownTask}}) {
		t.Fatalf("accepted %+v, want one task blocking the named task", cmds.accepted)
	}
	for _, relation := range []string{"related", "blocked_by"} {
		a := f.rpc("tools/call", `{"name":"create_task","arguments":{"project":"gordon","title":"T","relation":"`+
			relation+`"}}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != relationTasklessMessage {
			t.Errorf("%s without task_id: %+v, want %q", relation, a.Error, relationTasklessMessage)
		}
	}
	if len(cmds.accepted) != 1 {
		t.Fatalf("accepted %+v, want the one with task_id", cmds.accepted)
	}
}

// relationTasklessMessage refuses a relation without task_id.
const relationTasklessMessage = "relation needs task_id: without it the task is related to no task"
