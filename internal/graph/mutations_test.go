package graph_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
)

// TestEachMutationStoresItsCommand: every mutation stores the /v2/
// command of the same name on the task (Vikunja id 1000 + its id), its
// arguments carried over.
func TestEachMutationStoresItsCommand(t *testing.T) {
	cases := []struct {
		name, mutation, field string
		want                  event.Command
	}{
		{"start with an agent", `startTask(id: 1, key: "k", agent: "codex")`, "startTask",
			event.Command{Name: event.CommandStart, Agent: "codex"}},
		{"cancel", `cancelTask(id: 1, key: "k")`, "cancelTask", event.Command{Name: event.CommandCancel}},
		{"re-review", `rereview(id: 1, key: "k")`, "rereview", event.Command{Name: event.CommandReReview}},
		{"merge when green", `mergeWhenGreen(id: 1, key: "k")`, "mergeWhenGreen",
			event.Command{Name: event.CommandMergeWhenGreen}},
		{"set relation", `setRelation(id: 1, key: "k", kind: BLOCKED_BY, other: 2)`, "setRelation",
			event.Command{Name: event.CommandSetRelation,
				Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 1002}}},
		{"remove relation", `setRelation(id: 1, key: "k", kind: PARENT, other: "2", remove: true)`, "setRelation",
			event.Command{Name: event.CommandSetRelation,
				Relation: &event.CommandRelation{Kind: event.RelationParent, Other: 1002, Remove: true}}},
		{"run steps", `runSteps(id: 1, key: "k")`, "runSteps", event.Command{Name: event.CommandRunSteps}},
		{"retract all", `retract(id: 1, key: "k")`, "retract", event.Command{Name: event.CommandRetract}},
		{"retract one", `retract(id: 1, key: "k", comment: 9001)`, "retract",
			event.Command{Name: event.CommandRetract, Comment: 9001}},
		{"ask", `sendMessage(id: 1, key: "k", mode: ASK, text: "why **this**?")`, "sendMessage",
			event.Command{Name: event.CommandAsk, Text: "why **this**?"}},
		{"fix suggestions off", `setFixSuggestions(id: 1, key: "k", on: false)`, "setFixSuggestions",
			event.Command{Name: event.CommandSetFixSuggestions, FixSuggestions: new(false)}},
		{"fix suggestions on", `setFixSuggestions(id: 1, key: "k", on: true)`, "setFixSuggestions",
			event.Command{Name: event.CommandSetFixSuggestions, FixSuggestions: new(true)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := commandStore()
			wantData(t, run(t, s, `mutation { `+c.mutation+` { task command duplicate } }`),
				`{"`+c.field+`":{"task":"1","command":"`+string(c.want.Name)+`","duplicate":false}}`)
			c.want.Key, c.want.Task = "web-k", 1001
			if !reflect.DeepEqual(s.Commands, []event.Command{c.want}) {
				t.Fatalf("commands %+v, want %+v", s.Commands, c.want)
			}
		})
	}
}

func TestEachSchemaRelationKindIsTheCommands(t *testing.T) {
	for kind, want := range map[string]event.RelationKind{"PARENT": event.RelationParent, "SUBTASK": event.RelationSubtask,
		"BLOCKED_BY": event.RelationBlockedBy, "BLOCKING": event.RelationBlocking, "RELATED": event.RelationRelated} {
		s := commandStore()
		run(t, s, `mutation { setRelation(id: 1, key: "k", kind: `+kind+`, other: 2) { task } }`)
		if len(s.Commands) != 1 || s.Commands[0].Relation.Kind != want {
			t.Errorf("%s: commands %+v, want kind %s", kind, s.Commands, want)
		}
	}
}

func TestSetRelationToNoTaskIsRefused(t *testing.T) {
	s := commandStore()
	wantError(t, run(t, s, `mutation { setRelation(id: 1, key: "k", kind: RELATED, other: 9) { task } }`),
		"no such other task", `null`)
	if s.Reads["AcceptWebCommand"] != 0 {
		t.Errorf("AcceptWebCommand called %d times, want 0", s.Reads["AcceptWebCommand"])
	}
}

// TestMutationArgumentsTheCommandRefuses: what the /v2/ API refuses is
// refused with its reason, nothing stored.
func TestMutationArgumentsTheCommandRefuses(t *testing.T) {
	cases := map[string]struct{ mutation, want string }{
		"relation to itself": {`setRelation(id: 1, key: "k", kind: RELATED, other: 1)`,
			"bad command: a task cannot relate to itself"},
		"blank message": {`sendMessage(id: 1, key: "k", mode: ASK, text: " ")`, "bad command: text is required"},
		"long message": {`sendMessage(id: 1, key: "k", mode: ASK, text: "` + strings.Repeat("a", event.MaxAskText+1) + `")`,
			"bad command: text is over 16384 bytes"},
		"bad agent": {`startTask(id: 1, key: "k", agent: "claude opus")`,
			"bad command: agent must be 1 to 64 characters of A-Z a-z 0-9 . _ -"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := commandStore()
			wantError(t, run(t, s, `mutation { `+c.mutation+` { task } }`), c.want, `null`)
			if len(s.Commands) != 0 {
				t.Errorf("commands %+v, want none", s.Commands)
			}
		})
	}
}

func TestUnknownMessageModeIsRefusedByTheSchema(t *testing.T) {
	s := commandStore()
	a := run(t, s, `mutation { sendMessage(id: 1, key: "k", mode: DO, text: "x") { task } }`)
	if len(a.Errors) != 1 || !strings.Contains(a.Errors[0].Message, "DO") || len(s.Commands) != 0 {
		t.Fatalf("answer %+v, commands %+v; want the schema's refusal of DO", a, s.Commands)
	}
}

func TestCreateTaskStoresAProjectCommand(t *testing.T) {
	s := commandStore()
	wantData(t, run(t, s, `mutation { createTask(project: "wiki", key: "n1", title: "Fix it", description: "*now*") {
		project command duplicate } }`), `{"createTask":{"project":"wiki","command":"create-task","duplicate":false}}`)
	want := event.Command{Key: "web-n1", Name: event.CommandCreateTask, Project: "wiki",
		NewTask: &event.CommandSubtask{Title: "Fix it", Description: "*now*"}}
	if !reflect.DeepEqual(s.Commands, []event.Command{want}) {
		t.Fatalf("commands %+v, want %+v", s.Commands, want)
	}
	wantData(t, run(t, s, `mutation { createTask(project: "wiki", key: "n1", title: "Other") { duplicate } }`),
		`{"createTask":{"duplicate":true}}`)
	if len(s.Commands) != 1 {
		t.Fatalf("commands %+v, want the first only", s.Commands)
	}
	if s.Reads["TaskView"] != 0 {
		t.Errorf("TaskView read %d times, want none: no task yet", s.Reads["TaskView"])
	}
}

func TestCreateTaskWithoutADescription(t *testing.T) {
	s := commandStore()
	run(t, s, `mutation { createTask(project: "gordon", key: "n", title: "T") { duplicate } }`)
	if len(s.Commands) != 1 || *s.Commands[0].NewTask != (event.CommandSubtask{Title: "T"}) {
		t.Fatalf("commands %+v, want a task titled T without a description", s.Commands)
	}
}

func TestCreateTaskRefusals(t *testing.T) {
	cases := map[string]struct{ mutation, want string }{
		"unknown project": {`createTask(project: "nowhere", key: "k", title: "T")`, "no such project"},
		"bad key":         {`createTask(project: "gordon", key: "a b", title: "T")`, "key must be 1 to 124 characters of A-Z a-z 0-9 . _ : ~ -"},
		"blank title":     {`createTask(project: "gordon", key: "k", title: " ")`, "bad command: title is required"},
		"long title": {`createTask(project: "gordon", key: "k", title: "` + strings.Repeat("t", event.MaxSubtaskTitle+1) + `")`,
			"bad command: title is over 250 bytes"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := commandStore()
			wantError(t, run(t, s, `mutation { `+c.mutation+` { project } }`), c.want, `null`)
			if len(s.Commands) != 0 {
				t.Errorf("commands %+v, want none", s.Commands)
			}
		})
	}
}

// TestMessageModeWithoutACommandIsRefused: a mode the schema would take
// but no command answers is refused, nothing stored.
func TestMessageModeWithoutACommandIsRefused(t *testing.T) {
	s := commandStore()
	r := &graph.Resolver{Store: s}
	_, err := r.Mutation().SendMessage(context.Background(), 1, "k", graph.MessageMode("DO"), "x")
	if !errors.Is(err, graph.ErrBadCommand) || len(s.Commands) != 0 {
		t.Fatalf("SendMessage(DO) = %v with commands %+v, want ErrBadCommand and none", err, s.Commands)
	}
}
