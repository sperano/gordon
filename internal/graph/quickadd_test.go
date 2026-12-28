package graph_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

const quickAddFields = `line title project agent mode effort cores memory local manualSteps autoMerge ok problems
	relations { kind task title } chips { kind start end text value detail error }`

// TestParseQuickAddAnswersTheTaskItWouldCreate: the tokens' fields, the
// project's defaults for the others, the related tasks' titles.
func TestParseQuickAddAnswersTheTaskItWouldCreate(t *testing.T) {
	s := settingsStore()
	r := &graph.Resolver{Store: s, Routing: testRouting(), Choices: graph.Choices{
		Cores: map[string]int{"cores:8": 8}, Memory: map[string]string{"memory:16": "16Gi"}}}
	a := runResolver(t, r, `{ parseQuickAdd(line: "Add retry @claude-fable *local !max cores:cores:8 mem:memory:16 #parent:2 \\@home", project: "gordon") { `+quickAddFields+` } }`)
	wantData(t, a, `{"parseQuickAdd":{"line":"Add retry @claude-fable *local !max cores:cores:8 mem:memory:16 #parent:2 \\@home",
		"title":"Add retry @home","project":"gordon","agent":"claude-fable","mode":"ASK","effort":"max",
		"cores":"cores:8","memory":"memory:16",
		"local":true,"manualSteps":false,"autoMerge":true,"ok":true,"problems":[],
		"relations":[{"kind":"PARENT","task":"2","title":"Task B"}],
		"chips":[
			{"kind":"AGENT","start":10,"end":23,"text":"@claude-fable","value":"claude-fable","detail":null,"error":null},
			{"kind":"FLAG","start":24,"end":30,"text":"*local","value":"local","detail":null,"error":null},
			{"kind":"EFFORT","start":31,"end":35,"text":"!max","value":"max","detail":null,"error":null},
			{"kind":"CORES","start":36,"end":49,"text":"cores:cores:8","value":"cores:8","detail":null,"error":null},
			{"kind":"MEMORY","start":50,"end":63,"text":"mem:memory:16","value":"memory:16","detail":null,"error":null},
			{"kind":"RELATION","start":64,"end":73,"text":"#parent:2","value":"parent:2","detail":"Task B","error":null}]}}`)
	if len(s.Commands) != 0 {
		t.Fatalf("commands %+v: a parse stores nothing", s.Commands)
	}
}

// TestParseQuickAddTakesTheProjectsDefaults: a line setting nothing
// takes its project's agent, mode and effort; the +project token wins
// over the argument.
func TestParseQuickAddTakesTheProjectsDefaults(t *testing.T) {
	s := settingsStore()
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T", project: "gordon") { project agent mode effort ok } }`),
		`{"parseQuickAdd":{"project":"gordon","agent":"gpt-sol","mode":"ASK","effort":"high","ok":true}}`)
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T +wiki", project: "gordon") { project agent mode effort ok } }`),
		`{"parseQuickAdd":{"project":"wiki","agent":"claude-opus","mode":"DO","effort":null,"ok":true}}`)
	// Another agent than the default takes its own effort, not the default's.
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T @claude-opus *do", project: "gordon") { agent mode effort } }`),
		`{"parseQuickAdd":{"agent":"claude-opus","mode":"DO","effort":null}}`)
}

// TestParseQuickAddRefusesPlan: *plan and *discuss, the removed mode's
// tokens, are no mode or flag: the line is not saveable, its mode the
// project's default.
func TestParseQuickAddRefusesPlan(t *testing.T) {
	s := settingsStore()
	for _, token := range []string{"*plan", "*discuss"} {
		wantData(t, run(t, s, `{ parseQuickAdd(line: "T `+token+`", project: "gordon") { mode ok chips { value error } } }`),
			`{"parseQuickAdd":{"mode":"ASK","ok":false,"chips":[{"value":null,"error":"no mode or flag \"`+token[1:]+`\""}]}}`)
	}
}

func TestParseQuickAddFlagsWhatItCannotSave(t *testing.T) {
	cases := map[string]struct{ line, want string }{
		"unknown mode": {"T *dooo", `{"parseQuickAdd":{"title":"T","ok":false,"problems":[],
			"chips":[{"kind":"MODE","value":null,"error":"no mode or flag \"dooo\""}]}}`},
		"unknown agent": {"T @nobody", `{"parseQuickAdd":{"title":"T","ok":false,"problems":[],
			"chips":[{"kind":"AGENT","value":null,"error":"no agent \"nobody\""}]}}`},
		"unknown cores": {"T cores:wide", `{"parseQuickAdd":{"title":"T","ok":false,"problems":[],
			"chips":[{"kind":"CORES","value":null,"error":"no cores choice \"wide\""}]}}`},
		"unknown memory": {"T mem:huge", `{"parseQuickAdd":{"title":"T","ok":false,"problems":[],
			"chips":[{"kind":"MEMORY","value":null,"error":"no memory choice \"huge\""}]}}`},
		"effort of the default agent": {"T !max", `{"parseQuickAdd":{"title":"T","ok":false,"problems":[],
			"chips":[{"kind":"EFFORT","value":null,"error":"agent gpt-sol takes low, medium, high, xhigh"}]}}`},
		"no such task": {"T #9", `{"parseQuickAdd":{"title":"T","ok":false,"problems":[],
			"chips":[{"kind":"RELATION","value":null,"error":"no task #9"}]}}`},
		"ask without a lane": {"T +wiki *ask", `{"parseQuickAdd":{"title":"T","ok":false,"problems":[],
			"chips":[{"kind":"PROJECT","value":"wiki","error":null},{"kind":"MODE","value":null,"error":"project wiki has no chat lane"}]}}`},
		"no title": {"@gpt-sol", `{"parseQuickAdd":{"title":"","ok":false,"problems":["the title is empty"],
			"chips":[{"kind":"AGENT","value":"gpt-sol","error":null}]}}`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			a := run(t, settingsStore(), `{ parseQuickAdd(line: "`+c.line+`", project: "gordon") { title ok problems chips { kind value error } } }`)
			wantData(t, a, c.want)
		})
	}
}

// TestParseQuickAddAutoMerge: *auto-merge sets autoMerge while the
// policy names an auto-merge label and its trusted creator; without
// them its chip says why, and the line cannot be saved.
func TestParseQuickAddAutoMerge(t *testing.T) {
	const query = `{ parseQuickAdd(line: "T *auto-merge", project: "gordon") { autoMerge ok problems chips { kind value error } } }`
	wantData(t, run(t, settingsStore(), query), `{"parseQuickAdd":{"autoMerge":true,"ok":true,"problems":[],
		"chips":[{"kind":"FLAG","value":"auto-merge","error":null}]}}`)
	for name, edit := range map[string]func(*profile.Policy){
		"no creator": func(p *profile.Policy) { p.AutoMergeLabelCreator = "" },
		"no label":   func(p *profile.Policy) { p.AutoMergeLabel = "" },
	} {
		t.Run(name, func(t *testing.T) {
			off := testRouting()
			edit(&off.Policy)
			wantData(t, runResolver(t, &graph.Resolver{Store: settingsStore(), Routing: off}, query),
				`{"parseQuickAdd":{"autoMerge":false,"ok":false,"problems":[],
				"chips":[{"kind":"FLAG","value":null,"error":"auto-merge is not configured"}]}}`)
		})
	}
}

// TestParseQuickAddAutoMergeByDefault: a line without an auto-merge
// token takes auto-merge while it is configured, *no-auto-merge turns it
// off, and without the configuration it stays off.
func TestParseQuickAddAutoMergeByDefault(t *testing.T) {
	const fields = `{ autoMerge ok chips { value error } } }`
	wantData(t, run(t, settingsStore(), `{ parseQuickAdd(line: "T", project: "gordon") `+fields),
		`{"parseQuickAdd":{"autoMerge":true,"ok":true,"chips":[]}}`)
	wantData(t, run(t, settingsStore(), `{ parseQuickAdd(line: "T *no-auto-merge", project: "gordon") `+fields),
		`{"parseQuickAdd":{"autoMerge":false,"ok":true,"chips":[{"value":"no-auto-merge","error":null}]}}`)
	off := testRouting()
	off.Policy.AutoMergeLabel = ""
	wantData(t, runResolver(t, &graph.Resolver{Store: settingsStore(), Routing: off}, `{ parseQuickAdd(line: "T", project: "gordon") `+fields),
		`{"parseQuickAdd":{"autoMerge":false,"ok":true,"chips":[]}}`)
}

// TestParseQuickAddKeepsItsAutoMergeTokenUnresolved: a line the router
// does not resolve (no project, or a refusal) still reports the
// auto-merge its token chose: *auto-merge on, and *no-auto-merge off
// although the project defaults to on.
func TestParseQuickAddKeepsItsAutoMergeTokenUnresolved(t *testing.T) {
	wantData(t, run(t, settingsStore(), `{ parseQuickAdd(line: "T *auto-merge") { autoMerge ok } }`),
		`{"parseQuickAdd":{"autoMerge":true,"ok":false}}`)
	s := settingsStore()
	gordon := s.Settings["gordon"]
	gordon.DefaultAgent = "retired"
	s.Settings["gordon"] = gordon
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T *auto-merge", project: "gordon") { autoMerge ok problems } }`),
		`{"parseQuickAdd":{"autoMerge":true,"ok":false,"problems":["no agent \"retired\""]}}`)
	wantData(t, run(t, s, `{ parseQuickAdd(line: "T *no-auto-merge", project: "gordon") { autoMerge ok problems } }`),
		`{"parseQuickAdd":{"autoMerge":false,"ok":false,"problems":["no agent \"retired\""]}}`)
}

func TestParseQuickAddWithoutAProject(t *testing.T) {
	a := run(t, settingsStore(), `{ parseQuickAdd(line: "T !max") { project agent mode effort ok problems chips { value error } } }`)
	wantData(t, a, `{"parseQuickAdd":{"project":null,"agent":null,"mode":null,"effort":null,"ok":false,
		"problems":["name a project: +project"],"chips":[{"value":"max","error":null}]}}`)
}

// TestParseQuickAddOfAProjectWithoutAnAgent: what the router would
// refuse that no chip says is a problem.
func TestParseQuickAddOfAProjectWithoutAnAgent(t *testing.T) {
	s := settingsStore()
	gordon := s.Settings["gordon"]
	gordon.DefaultAgent = "retired"
	s.Settings["gordon"] = gordon
	a := run(t, s, `{ parseQuickAdd(line: "T", project: "gordon") { agent ok problems } }`)
	wantData(t, a, `{"parseQuickAdd":{"agent":null,"ok":false,"problems":["no agent \"retired\""]}}`)
}

// TestParseQuickAddCapsItsRelations: the relation past
// event.MaxNewTaskRelations is a chip error and is not read.
func TestParseQuickAddCapsItsRelations(t *testing.T) {
	s := settingsStore()
	line := "T"
	for id := int64(1); id <= event.MaxNewTaskRelations+1; id++ {
		if id > int64(len(s.Views)) {
			s.Views = append(s.Views, view(id, store.StatusBacklog, 0))
		}
		line += fmt.Sprintf(" #%d", id)
	}
	a := run(t, s, `{ parseQuickAdd(line: "`+line+`", project: "gordon") { ok relations { task } chips { kind error } } }`)
	var data struct {
		ParseQuickAdd struct {
			OK        bool
			Relations []struct{ Task string }
			Chips     []struct {
				Kind  string
				Error *string
			}
		}
	}
	if err := json.Unmarshal(a.Data, &data); err != nil {
		t.Fatal(err)
	}
	got := data.ParseQuickAdd
	if got.OK || len(got.Relations) != event.MaxNewTaskRelations || len(got.Chips) != event.MaxNewTaskRelations+1 {
		t.Fatalf("answer %s: want not ok, %d relations, %d chips", a.Data, event.MaxNewTaskRelations, event.MaxNewTaskRelations+1)
	}
	want := fmt.Sprintf("a new task takes at most %d relations", event.MaxNewTaskRelations)
	for i, c := range got.Chips {
		if i < event.MaxNewTaskRelations && c.Error != nil {
			t.Errorf("chip %d error %q, want none", i, *c.Error)
		}
		if i == event.MaxNewTaskRelations && (c.Error == nil || *c.Error != want) {
			t.Errorf("last chip error %v, want %q", c.Error, want)
		}
	}
	if n := s.Reads["TaskView"]; n != event.MaxNewTaskRelations {
		t.Fatalf("TaskView read %d times, want %d: the extra relation is not read", n, event.MaxNewTaskRelations)
	}
}

func TestParseQuickAddHidesADatabaseFailure(t *testing.T) {
	for _, method := range []string{"ProjectSettings", "TaskView"} {
		s := settingsStore()
		s.Fail = map[string]error{method: errors.New("down")}
		if a := run(t, s, `{ parseQuickAdd(line: "T #1", project: "gordon") { ok } }`); len(a.Errors) != 1 {
			t.Fatalf("%s failing: answer %+v, want the failure", method, a)
		}
	}
}
