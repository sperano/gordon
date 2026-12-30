package graph_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// TestEachMutationStoresItsCommand: every mutation stores the /v2/
// command of the same name on the task, its
// arguments carried over.
func TestEachMutationStoresItsCommand(t *testing.T) {
	cases := []struct {
		name, mutation, field string
		want                  event.Command
	}{
		{"start with an agent", `startTask(id: 1, key: "k", agent: "codex")`, "startTask",
			event.Command{Name: event.CommandStart, Agent: "codex"}},
		{"cancel", `cancelTask(id: 1, key: "k")`, "cancelTask", event.Command{Name: event.CommandCancel}},
		{"restart", `restartTask(id: 1, key: "k")`, "restartTask", event.Command{Name: event.CommandRestart}},
		{"restart chat session", `restartChatSession(id: 1, key: "k")`, "restartChatSession",
			event.Command{Name: event.CommandRestartSession}},
		{"re-review", `rereview(id: 1, key: "k")`, "rereview", event.Command{Name: event.CommandReReview}},
		{"merge when green", `mergeWhenGreen(id: 1, key: "k")`, "mergeWhenGreen",
			event.Command{Name: event.CommandMergeWhenGreen}},
		{"cancel merge when green", `cancelMergeWhenGreen(id: 1, key: "k")`, "cancelMergeWhenGreen",
			event.Command{Name: event.CommandCancelMergeWhenGreen}},
		{"merge", `mergePullRequest(id: 1, key: "k")`, "mergePullRequest", event.Command{Name: event.CommandMerge}},
		{"set relation", `setRelation(id: 1, key: "k", kind: BLOCKED_BY, other: 2)`, "setRelation",
			event.Command{Name: event.CommandSetRelation,
				Relation: &event.CommandRelation{Kind: event.RelationBlockedBy, Other: 2}}},
		{"remove relation", `setRelation(id: 1, key: "k", kind: PARENT, other: "2", remove: true)`, "setRelation",
			event.Command{Name: event.CommandSetRelation,
				Relation: &event.CommandRelation{Kind: event.RelationParent, Other: 2, Remove: true}}},
		{"run steps", `runSteps(id: 1, key: "k")`, "runSteps", event.Command{Name: event.CommandRunSteps}},
		{"retract all", `retract(id: 1, key: "k")`, "retract", event.Command{Name: event.CommandRetract}},
		{"retract a message", `retract(id: 1, key: "k", message: 12)`, "retract",
			event.Command{Name: event.CommandRetract, Message: 12}},
		{"ask", `sendMessage(id: 1, key: "k", mode: ASK, text: "why **this**?")`, "sendMessage",
			event.Command{Name: event.CommandAsk, Text: "why **this**?"}},
		{"fix suggestions off", `setFixSuggestions(id: 1, key: "k", on: false)`, "setFixSuggestions",
			event.Command{Name: event.CommandSetFixSuggestions, FixSuggestions: new(false)}},
		{"fix suggestions on", `setFixSuggestions(id: 1, key: "k", on: true)`, "setFixSuggestions",
			event.Command{Name: event.CommandSetFixSuggestions, FixSuggestions: new(true)}},
		{"set agent", `setAgent(id: 1, key: "k", agent: "claude-sonnet")`, "setAgent",
			event.Command{Name: event.CommandSetAgent, Agent: "claude-sonnet"}},
		{"set resources", `setResources(id: 1, key: "k", cores: "cores-8", memory: "")`, "setResources",
			event.Command{Name: event.CommandSetResources, Resources: &event.CommandResources{Cores: "cores-8"}}},
		{"set memory", `setResources(id: 1, key: "k", cores: "", memory: "16Gi")`, "setResources",
			event.Command{Name: event.CommandSetResources, Resources: &event.CommandResources{Memory: "16Gi"}}},
		{"set account", `setAccount(id: 1, key: "k", account: "secondary")`, "setAccount",
			event.Command{Name: event.CommandSetAccount, Account: new("secondary")}},
		{"clear account", `setAccount(id: 1, key: "k", account: "")`, "setAccount",
			event.Command{Name: event.CommandSetAccount, Account: new("")}},
		{"move", `moveTask(id: 1, key: "k", project: "dummy")`, "moveTask",
			event.Command{Name: event.CommandMove, Project: "dummy"}},
		{"delete", `deleteTask(id: 1, key: "k")`, "deleteTask", event.Command{Name: event.CommandDelete}},
		{"do", `sendMessage(id: 1, key: "k", mode: DO, text: "wrap the call, *then* go")`, "sendMessage",
			event.Command{Name: event.CommandDo, Text: "wrap the call, *then* go"}},
		{"note", `sendMessage(id: 1, key: "k", mode: NOTE, text: "tried *X*, it failed")`, "sendMessage",
			event.Command{Name: event.CommandNote, Text: "tried *X*, it failed"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := commandStore()
			wantData(t, run(t, s, `mutation { `+c.mutation+` { task command duplicate } }`),
				`{"`+c.field+`":{"task":"1","command":"`+string(c.want.Name)+`","duplicate":false}}`)
			c.want.Key, c.want.Task = "web-k", 1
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
		"blank do":      {`sendMessage(id: 1, key: "k", mode: DO, text: " ")`, "bad command: text is required"},
		"blank note":    {`sendMessage(id: 1, key: "k", mode: NOTE, text: " ")`, "bad command: text is required"},
		"long do": {`sendMessage(id: 1, key: "k", mode: DO, text: "` + strings.Repeat("a", event.MaxAskText+1) + `")`,
			"bad command: text is over 16384 bytes"},
		"retract of a comment": {`retract(id: 1, key: "k", comment: 9001)`,
			"bad command: retract takes a message, no longer a comment"},
		"retract of a comment and a message": {`retract(id: 1, key: "k", comment: 9001, message: 12)`,
			"bad command: retract takes a message, no longer a comment"},
		"long message": {`sendMessage(id: 1, key: "k", mode: ASK, text: "` + strings.Repeat("a", event.MaxAskText+1) + `")`,
			"bad command: text is over 16384 bytes"},
		"move without a project": {`moveTask(id: 1, key: "k", project: "")`,
			"bad command: project must be 1 to 64 characters of A-Z a-z 0-9 . _ -"},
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
	a := run(t, s, `mutation { sendMessage(id: 1, key: "k", mode: REVIEW, text: "x") { task } }`)
	if len(a.Errors) != 1 || !strings.Contains(a.Errors[0].Message, "REVIEW") || len(s.Commands) != 0 {
		t.Fatalf("answer %+v, commands %+v; want the schema's refusal of REVIEW", a, s.Commands)
	}
}

// TestSendMessageKeyRepeatedIsOneMessage: a do sent again under its key
// (a retry after a lost answer) is the same message, whatever it says
// the second time.
func TestSendMessageKeyRepeatedIsOneMessage(t *testing.T) {
	s := commandStore()
	wantData(t, run(t, s, `mutation { sendMessage(id: 1, key: "m1", mode: DO, text: "first") { duplicate } }`),
		`{"sendMessage":{"duplicate":false}}`)
	wantData(t, run(t, s, `mutation { sendMessage(id: 1, key: "m1", mode: DO, text: "second") { duplicate } }`),
		`{"sendMessage":{"duplicate":true}}`)
	want := []event.Command{{Key: "web-m1", Task: 1, Name: event.CommandDo, Text: "first"}}
	if !reflect.DeepEqual(s.Commands, want) {
		t.Fatalf("commands %+v, want %+v", s.Commands, want)
	}
}

// TestMessageModes: a started task takes a do and a note in any
// configured project, an ask only where the project has an ask lane, and
// nothing in a project the configuration does not name.
func TestMessageModes(t *testing.T) {
	for project, want := range map[string]string{"gordon": `["ASK","DO","NOTE"]`, "wiki": `["DO","NOTE"]`, "gone": `[]`} {
		v := view(1, store.StatusWaitingOnYou, 0)
		v.Row.Project = project
		s := &graphtest.Store{Views: []store.TaskView{v}}
		wantData(t, run(t, s, `{ task(id: 1) { messageModes } }`), `{"task":{"messageModes":`+want+`}}`)
	}
}

// TestMessageModesByStatus: a task not started (backlog, queued) or
// closed (done, won't do) offers no do (the worker refuses one), keeping
// its ask lane and the note; a started task (running, in review, ready
// to merge, waiting on the owner) offers it.
func TestMessageModesByStatus(t *testing.T) {
	started := map[store.TaskStatus]bool{store.StatusRunning: true, store.StatusWaitingOnYou: true,
		store.StatusReview: true, store.StatusReadyToMerge: true}
	for _, status := range []store.TaskStatus{store.StatusBacklog, store.StatusQueued, store.StatusRunning,
		store.StatusWaitingOnYou, store.StatusReview, store.StatusReadyToMerge, store.StatusDone, store.StatusWontDo} {
		for project, want := range map[string]string{"gordon": `["ASK","DO","NOTE"]`, "wiki": `["DO","NOTE"]`} {
			if !started[status] {
				want = strings.Replace(want, `"DO",`, "", 1)
			}
			v := view(1, status, 0)
			v.Row.Project = project
			s := &graphtest.Store{Views: []store.TaskView{v}}
			a := run(t, s, `{ task(id: 1) { messageModes } }`)
			if len(a.Errors) > 0 || string(a.Data) != `{"task":{"messageModes":`+want+`}}` {
				t.Errorf("%s in %s: %s (%q), want %s", status, project, a.Data, a.messages(), want)
			}
		}
	}
}

// TestSendMessageHasNoPlanMode: PLAN is no MessageMode: the schema
// refuses it, nothing stored.
func TestSendMessageHasNoPlanMode(t *testing.T) {
	s := commandStore()
	a := run(t, s, `mutation { sendMessage(id: 1, key: "k", mode: PLAN, text: "how would you split it?") { task } }`)
	if got := a.messages(); len(got) != 1 || got[0] != `Value "PLAN" does not exist in "MessageMode!" enum.` {
		t.Fatalf("PLAN: errors %q, want the schema's refusal", got)
	}
	if len(s.Commands) != 0 {
		t.Fatalf("commands %+v, want none", s.Commands)
	}
}

func TestCreateTaskStoresAProjectCommand(t *testing.T) {
	s := commandStore()
	wantData(t, run(t, s, `mutation { createTask(project: "wiki", key: "n1", title: "Fix it", description: "*now*") {
		project command duplicate } }`), `{"createTask":{"project":"wiki","command":"create-task","duplicate":false}}`)
	want := event.Command{Key: "web-n1", Name: event.CommandCreateTask, Project: "wiki",
		NewTask: &event.CommandNewTask{Title: "Fix it", Description: "*now*"}}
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
	if len(s.Commands) != 1 || !reflect.DeepEqual(*s.Commands[0].NewTask, event.CommandNewTask{Title: "T"}) {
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
	_, err := r.Mutation().SendMessage(context.Background(), 1, "k", graph.MessageMode("REVIEW"), "x")
	if !errors.Is(err, graph.ErrBadCommand) || len(s.Commands) != 0 {
		t.Fatalf("SendMessage(REVIEW) = %v with commands %+v, want ErrBadCommand and none", err, s.Commands)
	}
}

// TestTaskMoveProjects: a task's move targets are every configured
// project but its own, sorted by name regardless of the configuration's
// order; a task of a project the configuration does not name has none.
func TestTaskMoveProjects(t *testing.T) {
	routing := testRouting()
	routing.Projects = append([]profile.Project{{Name: "dummy", ID: 3}, {Name: "alpha", ID: 4}}, routing.Projects...)
	for project, want := range map[string]string{
		"gordon": `["alpha","dummy","wiki"]`,
		"dummy":  `["alpha","gordon","wiki"]`,
		"gone":   `[]`,
	} {
		v := view(1, store.StatusBacklog, 0)
		v.Row.Project = project
		r := &graph.Resolver{Store: &graphtest.Store{Views: []store.TaskView{v}}, Routing: routing}
		wantData(t, runResolver(t, r, `{ task(id: 1) { moveProjects } }`), `{"task":{"moveProjects":`+want+`}}`)
	}
}

// TestTaskAgents: a task of a configured project may be set to any
// configured agent, sorted; one of a project the configuration does not
// name to none.
func TestTaskAgents(t *testing.T) {
	all := `["claude-fable","claude-haiku","claude-opus","claude-sonnet","deepseek","gpt-astra","gpt-sol","qwen-coder"]`
	for project, want := range map[string]string{"gordon": all, "gone": `[]`} {
		v := view(1, store.StatusBacklog, 0)
		v.Row.Project = project
		s := &graphtest.Store{Views: []store.TaskView{v}}
		wantData(t, run(t, s, `{ task(id: 1) { agents } }`), `{"task":{"agents":`+want+`}}`)
	}
}
