package graph_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// settingsStore is commandStore with gordon's settings row: codex-like
// gpt-sol by default, in ask mode, at effort high. wiki has no row.
func settingsStore() *graphtest.Store {
	s := commandStore()
	s.Settings = map[string]store.ProjectSettings{"gordon": {Project: "gordon", DefaultAgent: "gpt-sol",
		DefaultMode: store.ModeAsk, DefaultEffort: "high"}}
	return s
}

// TestNewTaskOptions: each configured project with its defaults as a
// task naming nothing takes them (the settings row's, else the
// configuration's agent and do), and ASK only with an ask lane.
func TestNewTaskOptions(t *testing.T) {
	a := run(t, settingsStore(), `{ newTaskOptions { project defaultAgent defaultMode defaultEffort modes } }`)
	wantData(t, a, `{"newTaskOptions":[
		{"project":"gordon","defaultAgent":"gpt-sol","defaultMode":"ASK","defaultEffort":"high","modes":["ASK","DO"]},
		{"project":"wiki","defaultAgent":"claude-opus","defaultMode":"DO","defaultEffort":null,"modes":["DO"]}]}`)
}

// TestNewTaskOptionsDefaultAutoMerge: a new task takes auto merge by
// default while the policy names an auto-merge label and its trusted
// creator, not without either.
func TestNewTaskOptionsDefaultAutoMerge(t *testing.T) {
	const query = `{ newTaskOptions { project defaultAutoMerge } }`
	wantData(t, run(t, settingsStore(), query),
		`{"newTaskOptions":[{"project":"gordon","defaultAutoMerge":true},{"project":"wiki","defaultAutoMerge":true}]}`)
	for name, edit := range map[string]func(*profile.Policy){
		"no creator": func(p *profile.Policy) { p.AutoMergeLabelCreator = "" },
		"no label":   func(p *profile.Policy) { p.AutoMergeLabel = "" },
	} {
		t.Run(name, func(t *testing.T) {
			off := testRouting()
			edit(&off.Policy)
			wantData(t, runResolver(t, &graph.Resolver{Store: settingsStore(), Routing: off}, query),
				`{"newTaskOptions":[{"project":"gordon","defaultAutoMerge":false},{"project":"wiki","defaultAutoMerge":false}]}`)
		})
	}
}

func TestNewTaskOptionsListEveryAgentByName(t *testing.T) {
	s := settingsStore()
	a := run(t, s, `{ newTaskOptions { agents { name efforts } } }`)
	if len(a.Errors) != 0 {
		t.Fatalf("errors %q", a.messages())
	}
	var data struct {
		NewTaskOptions []struct {
			Agents []struct {
				Name    string
				Efforts []string
			}
		}
	}
	if err := json.Unmarshal(a.Data, &data); err != nil {
		t.Fatal(err)
	}
	agents := data.NewTaskOptions[0].Agents
	var names []string
	for _, ag := range agents {
		names = append(names, ag.Name)
	}
	want := []string{"claude-fable", "claude-haiku", "claude-opus", "claude-sonnet", "deepseek", "gpt-astra", "gpt-sol", "qwen-coder"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("agents %q, want %q", names, want)
	}
	if !reflect.DeepEqual(agents[4].Efforts, []string{}) || !reflect.DeepEqual(agents[6].Efforts, []string{"low", "medium", "high", "xhigh"}) {
		t.Fatalf("efforts of deepseek %q and gpt-sol %q, want none and codex's", agents[4].Efforts, agents[6].Efforts)
	}
}

// TestNewTaskOptionsOfAProjectWhoseDefaultAgentIsGone: a settings row
// naming an agent no longer configured leaves the default agent null
// and keeps its mode.
func TestNewTaskOptionsOfAProjectWhoseDefaultAgentIsGone(t *testing.T) {
	s := commandStore()
	s.Settings = map[string]store.ProjectSettings{"gordon": {Project: "gordon", DefaultAgent: "retired", DefaultMode: store.ModeAsk}}
	a := run(t, s, `{ newTaskOptions { project defaultAgent defaultMode } }`)
	wantData(t, a, `{"newTaskOptions":[{"project":"gordon","defaultAgent":null,"defaultMode":"ASK"},
		{"project":"wiki","defaultAgent":"claude-opus","defaultMode":"DO"}]}`)
}

func TestNewTaskOptionsHideADatabaseFailure(t *testing.T) {
	s := commandStore()
	s.Fail = map[string]error{"ProjectSettings": errors.New("down")}
	if a := run(t, s, `{ newTaskOptions { project } }`); len(a.Errors) != 1 {
		t.Fatalf("answer %+v, want the failure", a)
	}
}

// TestCreateTaskStoresItsTypedFields: the fields are stored as sent (the
// worker resolves the defaults), relations by Gordon id.
func TestCreateTaskStoresItsTypedFields(t *testing.T) {
	s := settingsStore()
	r := &graph.Resolver{Store: s, Routing: testRouting(), Choices: graph.Choices{
		Cores: map[string]int{"cores:8": 8}, Memory: map[string]string{"memory:16": "16Gi"}}}
	wantData(t, runResolver(t, r, `mutation { createTask(project: "gordon", key: "n1", title: "Fix it", description: "*now* @x",
		fields: {agent: "claude-fable", mode: DO, effort: "max", local: true, manualSteps: true, autoMerge: true, send: true,
			cores: "cores:8", memory: "memory:16", priority: URGENT,
			relations: [{kind: PARENT, other: 1}, {kind: BLOCKED_BY, other: "2"}]}) { project command duplicate } }`),
		`{"createTask":{"project":"gordon","command":"create-task","duplicate":false}}`)
	want := event.Command{Key: "web-n1", Name: event.CommandCreateTask, Project: "gordon",
		NewTask: &event.CommandNewTask{Title: "Fix it", Description: "*now* @x", Agent: "claude-fable", Mode: "do",
			Effort: "max", Cores: "cores:8", Memory: "memory:16", Priority: event.PriorityUrgent, Local: true, ManualSteps: true,
			AutoMerge: new(true), Send: true, Relations: []event.CommandRelation{
				{Kind: event.RelationParent, Other: 1}, {Kind: event.RelationBlockedBy, Other: 2}}}}
	if !reflect.DeepEqual(s.Commands, []event.Command{want}) {
		t.Fatalf("commands %+v, want %+v", s.Commands, want)
	}
}

// TestCreateTaskAttachesUploads: the uploads are stored by id, in
// order; a store failure while they are checked stores nothing.
func TestCreateTaskAttachesUploads(t *testing.T) {
	s := settingsStore()
	s.Uploads = []int64{4, 12}
	wantData(t, run(t, s, `mutation { createTask(project: "gordon", key: "n", title: "T", fields: {attachments: [12, "4"]}) { duplicate } }`),
		`{"createTask":{"duplicate":false}}`)
	if len(s.Commands) != 1 || !reflect.DeepEqual(s.Commands[0].NewTask.Attachments, []int64{12, 4}) {
		t.Fatalf("commands %+v, want uploads 12 and 4", s.Commands)
	}
	s = settingsStore()
	s.Uploads = []int64{4}
	s.Fail = map[string]error{"MissingUploads": errors.New("down")}
	if a := run(t, s, `mutation { createTask(project: "gordon", key: "n", title: "T", fields: {attachments: [4]}) { duplicate } }`); len(a.Errors) != 1 || len(s.Commands) != 0 {
		t.Fatalf("answer %+v, commands %+v; want the failure and nothing stored", a, s.Commands)
	}
}

// TestCreateTaskLeavesDefaultsToTheWorker: empty fields are stored
// empty, not as the defaults read now.
func TestCreateTaskLeavesDefaultsToTheWorker(t *testing.T) {
	s := settingsStore()
	run(t, s, `mutation { createTask(project: "gordon", key: "n", title: "T", fields: {send: true}) { duplicate } }`)
	if len(s.Commands) != 1 || !reflect.DeepEqual(*s.Commands[0].NewTask, event.CommandNewTask{Title: "T", Send: true}) {
		t.Fatalf("commands %+v, want a sent task naming no field", s.Commands)
	}
}

func TestCreateTaskFieldRefusals(t *testing.T) {
	relations := ""
	for range event.MaxNewTaskRelations + 1 {
		relations += `{kind: RELATED, other: 1} `
	}
	attachments := ""
	for i := range event.MaxNewTaskAttachments + 1 {
		attachments += fmt.Sprintf("%d ", 30+i)
	}
	cases := map[string]struct{ fields, project, want string }{
		"no upload":          {`{attachments: [30, 99]}`, "gordon", "bad command: no upload 99"},
		"upload twice":       {`{attachments: [30, "30"]}`, "gordon", "bad command: upload 30 is attached twice"},
		"too many uploads":   {`{attachments: [` + attachments + `]}`, "gordon", "bad command: a new task takes at most 10 attachments"},
		"upload of id zero":  {`{attachments: [0]}`, "gordon", "an id must be a positive integer"},
		"unknown agent":      {`{agent: "nobody"}`, "gordon", `bad command: no agent "nobody"`},
		"bad agent":          {`{agent: "a b"}`, "gordon", "bad command: agent must be 1 to 64 characters of A-Z a-z 0-9 . _ -"},
		"effort not taken":   {`{agent: "gpt-sol", effort: "max"}`, "gordon", `bad command: agent gpt-sol does not take effort "max"`},
		"default not taken":  {`{effort: "max"}`, "gordon", `bad command: agent gpt-sol does not take effort "max"`},
		"unknown cores":      {`{cores: "cores:2"}`, "gordon", `bad command: no cores choice "cores:2"`},
		"unknown memory":     {`{memory: "memory:4"}`, "gordon", `bad command: no memory choice "memory:4"`},
		"ops without target": {`{mode: OPS}`, "gordon", "bad command: mode ops needs an ops_target, one of [cluster aws ansible]"},
		"ops uncovered":      {`{mode: OPS, opsTarget: AWS}`, "gordon", `bad command: ops target "aws" does not cover project gordon`},
		"target without ops": {`{mode: DO, opsTarget: AWS}`, "gordon", "bad command: only mode ops takes an ops_target"},
		"retired mode":       {`{mode: AWS_APPLY}`, "gordon", "bad command: mode AWS_APPLY: a new task takes one of [ASK DO OPS]"},
		"ask without a lane": {`{mode: ASK}`, "wiki", "bad command: project wiki has no chat lane"},
		"relation to none":   {`{relations: [{kind: RELATED, other: 9}]}`, "gordon", "no such other task"},
		"related twice":      {`{relations: [{kind: RELATED, other: 1}, {kind: PARENT, other: 1}]}`, "gordon", "bad command: task 1 is related twice"},
		"too many relations": {`{relations: [` + relations + `]}`, "gordon", "bad command: a new task takes at most 16 relations"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := settingsStore()
			s.Uploads = []int64{30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40}
			wantError(t, run(t, s, `mutation { createTask(project: "`+c.project+`", key: "k", title: "T", fields: `+c.fields+`) { project } }`),
				c.want, `null`)
			if len(s.Commands) != 0 {
				t.Errorf("commands %+v, want none", s.Commands)
			}
		})
	}
}

// TestCreateTaskRefusesAutoMergeWhenOff: without a trusted auto-merge
// label creator, an auto-merge task is refused and nothing stored.
func TestCreateTaskRefusesAutoMergeWhenOff(t *testing.T) {
	s := settingsStore()
	off := testRouting()
	off.Policy.AutoMergeLabelCreator = ""
	r := &graph.Resolver{Store: s, Routing: off}
	wantError(t, runResolver(t, r, `mutation { createTask(project: "gordon", key: "k", title: "T", fields: {autoMerge: true}) { project } }`),
		"bad command: auto-merge is not configured", `null`)
	if len(s.Commands) != 0 {
		t.Fatalf("commands %+v, want none", s.Commands)
	}
}

// TestCreateTaskWithoutADefaultAgent: a project whose default agent is
// gone takes a task only with an agent of its own.
func TestCreateTaskWithoutADefaultAgent(t *testing.T) {
	s := commandStore()
	s.Settings = map[string]store.ProjectSettings{"wiki": {Project: "wiki", DefaultAgent: "retired"}}
	wantError(t, run(t, s, `mutation { createTask(project: "wiki", key: "k", title: "T") { project } }`),
		`bad command: no agent "retired"`, `null`)
	wantData(t, run(t, s, `mutation { createTask(project: "wiki", key: "k", title: "T", fields: {agent: "gpt-sol"}) { duplicate } }`),
		`{"createTask":{"duplicate":false}}`)
}
