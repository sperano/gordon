package graph_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// settingsRead is when the tests' settings row was last written, and
// settingsWritten when an edit of it is.
var (
	settingsRead    = time.Date(2026, 12, 7, 10, 0, 0, 123456000, time.UTC)
	settingsWritten = time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)
)

// editStore is commandStore with gordon's settings, edited once by eric.
func editStore() *graphtest.Store {
	s := commandStore()
	s.Settings = map[string]store.ProjectSettings{"gordon": {Project: "gordon", DefaultAgent: "gpt-sol",
		Color: "blue", DefaultMode: store.ModeAsk, DefaultEffort: "high", Reviewers: []string{"pr-challenger"}, ConcurrencySlots: 2,
		FixSuggestions: true, UpdatedAt: settingsRead, UpdatedBy: "eric"}}
	s.SettingsNow = settingsWritten
	return s
}

// asOwner runs query as the owner eric.
func asOwner(t *testing.T, s graph.Store, query string) answer {
	t.Helper()
	return runResolver(t, &graph.Resolver{Store: s, Routing: testRouting(), Owner: "eric"}, query)
}

const settingsFields = `project color defaultAgent defaultMode defaultEffort reviewers concurrencySlots fixSuggestions updatedAt updatedBy`

// TestProjectSettingsPage: a configured project's settings, what an
// edit may take, and its ask lane with what the transcripts hold of it.
func TestProjectSettingsPage(t *testing.T) {
	s := editStore()
	s.Asks = map[string]store.AskActivity{"gordon/ask-gordon": {
		LastAsk:   &store.AskTurn{Task: 2, At: settingsRead, Detail: "ask"},
		LastReply: &store.AskTurn{Task: 1, At: settingsRead.Add(-time.Hour), Detail: "ask interrupted"}}}
	a := run(t, s, `{ projectSettings(project: "gordon") { project repository workspace projects modes
		reviewers maxConcurrencySlots colorPresets settings { `+settingsFields+` }
		askLane { session agent turnTimeoutSeconds lastAsk { task at status } lastReply { task at status } } } }`)
	wantData(t, a, `{"projectSettings":{"project":"gordon","repository":"","workspace":"","projects":["gordon","wiki"],
		"modes":["ASK","DO"],
		"reviewers":["pr-challenger","idiomatic-go","idiomatic-rust","idiomatic-swift","idiomatic-typescript"],
		"maxConcurrencySlots":100,
		"colorPresets":["#e53935","#f4511e","#fb8c00","#f6bf26","#7cb342","#33b679","#0b8043","#039be5","#3f51b5",
			"#7986cb","#8e24aa","#d81b60","#795548","#616161"],
		"settings":{"project":"gordon","color":"blue","defaultAgent":"gpt-sol","defaultMode":"ASK","defaultEffort":"high",
			"reviewers":["pr-challenger"],"concurrencySlots":2,"fixSuggestions":true,"updatedAt":"2026-12-07T10:00:00.123456Z","updatedBy":"eric"},
		"askLane":{"session":"ask-gordon","agent":"claude-fable","turnTimeoutSeconds":1800,
			"lastAsk":{"task":"2","at":"2026-12-07T10:00:00.123456Z","status":null},
			"lastReply":{"task":"1","at":"2026-12-07T09:00:00.123456Z","status":"interrupted"}}}}`)
}

// TestProjectSettingsPageWithoutARowOrALane: a project the worker has
// not seeded has no settings, one without an ask session no ask lane,
// and its transcripts are not read.
func TestProjectSettingsPageWithoutARowOrALane(t *testing.T) {
	s := editStore()
	a := run(t, s, `{ projectSettings(project: "wiki") { project settings { project } askLane { session } agents { name } } }`)
	if len(a.Errors) != 0 {
		t.Fatalf("errors %q", a.messages())
	}
	var data struct {
		ProjectSettings struct {
			Settings, AskLane *struct{}
			Agents            []struct{ Name string }
		}
	}
	decode(t, a, &data)
	if p := data.ProjectSettings; p.Settings != nil || p.AskLane != nil || len(p.Agents) != 8 {
		t.Fatalf("page %+v, want no settings, no ask lane and the eight agents", p)
	}
	if s.Reads["AskActivity"] != 0 {
		t.Fatalf("the transcripts were read %d times for a project without an ask lane", s.Reads["AskActivity"])
	}
}

func TestProjectSettingsPageOfACompletedReplyHasNoStatus(t *testing.T) {
	s := editStore()
	s.Asks = map[string]store.AskActivity{"gordon/ask-gordon": {LastReply: &store.AskTurn{Task: 1, At: settingsRead, Detail: "ask"}}}
	wantData(t, run(t, s, `{ projectSettings(project: "gordon") { askLane { lastAsk { task } lastReply { task status } } } }`),
		`{"projectSettings":{"askLane":{"lastAsk":null,"lastReply":{"task":"1","status":null}}}}`)
}

func TestProjectSettingsPageRefusals(t *testing.T) {
	wantError(t, run(t, editStore(), `{ projectSettings(project: "nowhere") { project } }`), "no such project", `{"projectSettings":null}`)
	for _, method := range []string{"ProjectSettings", "AskActivity"} {
		s := editStore()
		s.Fail = map[string]error{method: errors.New("down")}
		wantError(t, run(t, s, `{ projectSettings(project: "gordon") { project } }`), "down", `{"projectSettings":null}`)
	}
	// A default mode the enum lacks, the removed discuss included.
	for _, mode := range []store.TaskMode{"sideways", "discuss"} {
		s := editStore()
		s.Settings["gordon"] = store.ProjectSettings{Project: "gordon", DefaultMode: mode}
		wantError(t, run(t, s, `{ projectSettings(project: "gordon") { project } }`),
			`project gordon: unknown default mode "`+string(mode)+`"`, `{"projectSettings":null}`)
	}
}

const editGordon = `mutation { updateProjectSettings(project: "gordon", settings: {color: "teal", defaultAgent: "claude-fable",
	defaultMode: DO, defaultEffort: "max", reviewers: ["idiomatic-go", "pr-challenger"], concurrencySlots: 3, fixSuggestions: false}`

// TestUpdateProjectSettingsReplacesThem: the edit replaces every field,
// records the owner and answers the stored row.
func TestUpdateProjectSettingsReplacesThem(t *testing.T) {
	s := editStore()
	s.Settings["gordon"] = store.ProjectSettings{Project: "gordon", Color: "blue", DefaultAgent: "gpt-sol", DefaultMode: store.ModeAsk,
		FixSuggestions: true, UpdatedAt: settingsRead, UpdatedBy: "someone"}
	wantData(t, asOwner(t, s, editGordon+`) { `+settingsFields+` } }`),
		`{"updateProjectSettings":{"project":"gordon","color":"teal","defaultAgent":"claude-fable","defaultMode":"DO",
			"defaultEffort":"max","reviewers":["idiomatic-go","pr-challenger"],"concurrencySlots":3,
			"fixSuggestions":false,"updatedAt":"2026-12-07T11:00:00Z","updatedBy":"eric"}}`)
	want := store.ProjectSettings{Project: "gordon", Color: "teal", DefaultAgent: "claude-fable", DefaultMode: store.ModeDo,
		DefaultEffort: "max", Reviewers: []string{"idiomatic-go", "pr-challenger"}, ConcurrencySlots: 3,
		Resources: &store.ResourceDefaults{}, SessionAgents: &store.SessionAgents{}, UpdatedAt: settingsWritten,
		UpdatedBy: "eric"}
	if !reflect.DeepEqual(s.Settings["gordon"], want) {
		t.Fatalf("stored %+v, want %+v", s.Settings["gordon"], want)
	}
}

func TestUpdateProjectSettingsClearsColor(t *testing.T) {
	s := editStore()
	wantData(t, asOwner(t, s, `mutation { updateProjectSettings(project: "gordon", settings: {color: "", defaultAgent: "gpt-sol",
		defaultMode: DO, defaultEffort: "high", reviewers: ["pr-challenger"], concurrencySlots: 2, fixSuggestions: true}) { color } }`),
		`{"updateProjectSettings":{"color":""}}`)
	if got := s.Settings["gordon"].Color; got != "" {
		t.Fatalf("stored color %q, want empty", got)
	}
}

// TestUpdateProjectSettingsNullEffortIsTheAgentsOwn: a null effort and
// no reviewer store the empty ones; fix suggestions off are turned on.
func TestUpdateProjectSettingsNullEffortIsTheAgentsOwn(t *testing.T) {
	s := editStore()
	s.Settings["gordon"] = store.ProjectSettings{Project: "gordon", Color: "blue", DefaultAgent: "gpt-sol", DefaultMode: store.ModeAsk,
		UpdatedAt: settingsRead, UpdatedBy: "eric"}
	wantData(t, asOwner(t, s, `mutation { updateProjectSettings(project: "gordon", settings: {defaultAgent: "deepseek",
		defaultMode: DO, defaultEffort: null, reviewers: [], concurrencySlots: 0, fixSuggestions: true}) { defaultEffort reviewers concurrencySlots fixSuggestions } }`),
		`{"updateProjectSettings":{"defaultEffort":null,"reviewers":[],"concurrencySlots":0,"fixSuggestions":true}}`)
	if got := s.Settings["gordon"]; got.Color != "blue" || got.DefaultEffort != "" || len(got.Reviewers) != 0 || got.DefaultMode != store.ModeDo ||
		!got.FixSuggestions {
		t.Fatalf("stored %+v, want blue, no effort, no reviewer, do and fix suggestions on", got)
	}
}

// TestUpdateProjectSettingsIfUnchanged: with ifUpdatedAt the edit is
// written only to the settings as they were read.
func TestUpdateProjectSettingsIfUnchanged(t *testing.T) {
	s := editStore()
	wantData(t, asOwner(t, s, `mutation { updateProjectSettings(project: "gordon", settings: {defaultAgent: "claude-fable",
		defaultMode: DO, defaultEffort: "max", reviewers: ["idiomatic-go", "pr-challenger"], concurrencySlots: 3,
		fixSuggestions: false}, ifUpdatedAt: "2026-12-07T10:00:00.123456Z") { color defaultAgent updatedAt } }`),
		`{"updateProjectSettings":{"color":"blue","defaultAgent":"claude-fable","updatedAt":"2026-12-07T11:00:00Z"}}`)
	if got := s.Settings["gordon"].Color; got != "blue" {
		t.Fatalf("conditional edit stored color %q, want blue", got)
	}
	before := s.Settings["gordon"]
	wantError(t, asOwner(t, s, `mutation { updateProjectSettings(project: "gordon", settings: {defaultAgent: "gpt-sol",
		defaultMode: DO, reviewers: [], concurrencySlots: 0, fixSuggestions: true}, ifUpdatedAt: "2026-12-07T10:00:00.123456Z") { project } }`),
		"the settings were edited since you read them: reload, then edit again", `null`)
	if !reflect.DeepEqual(s.Settings["gordon"], before) {
		t.Fatalf("a refused edit changed the settings: %+v", s.Settings["gordon"])
	}
}

func TestUpdateProjectSettingsRefusals(t *testing.T) {
	edit := func(project, settings string) string {
		return `mutation { updateProjectSettings(project: "` + project + `", settings: ` + settings + `) { project } }`
	}
	cases := map[string]struct{ query, want string }{
		"unknown project": {edit("nowhere", `{defaultAgent: "gpt-sol", defaultMode: DO, reviewers: [], concurrencySlots: 0, fixSuggestions: true}`),
			"no such project"},
		"not seeded": {edit("wiki", `{defaultAgent: "gpt-sol", defaultMode: DO, reviewers: [], concurrencySlots: 0, fixSuggestions: true}`),
			"project has no settings yet: the worker seeds them when it starts"},
		"unknown agent": {edit("gordon", `{defaultAgent: "nobody", defaultMode: DO, reviewers: [], concurrencySlots: 0, fixSuggestions: true}`),
			`invalid project settings: default_agent "nobody" is not a configured agent`},
		"label mode": {edit("gordon", `{defaultAgent: "gpt-sol", defaultMode: AWS_APPLY, reviewers: [], concurrencySlots: 0, fixSuggestions: true}`),
			`invalid project settings: default_mode "aws-apply": want one of [ask do]`},
		"removed plan mode": {edit("gordon", `{defaultAgent: "gpt-sol", defaultMode: PLAN, reviewers: [], concurrencySlots: 0, fixSuggestions: true}`),
			`Value "PLAN" does not exist in "TaskMode!" enum.`},
		"effort not taken": {edit("gordon", `{defaultAgent: "gpt-sol", defaultMode: DO, defaultEffort: "max", reviewers: [], concurrencySlots: 0, fixSuggestions: true}`),
			`invalid project settings: default_effort "max": agent gpt-sol takes ["low" "medium" "high" "xhigh"]`},
		"unknown reviewer": {edit("gordon", `{defaultAgent: "gpt-sol", defaultMode: DO, reviewers: ["nobody"], concurrencySlots: 0, fixSuggestions: true}`),
			`invalid project settings: reviewer "nobody" is not a configured reviewer`},
		"too many slots": {edit("gordon", `{defaultAgent: "gpt-sol", defaultMode: DO, reviewers: [], concurrencySlots: 101, fixSuggestions: true}`),
			"invalid project settings: concurrency_slots 101: want 0 (unbounded) to 100"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := editStore()
			before := s.Settings["gordon"]
			wantError(t, asOwner(t, s, c.query), c.want, `null`)
			if !reflect.DeepEqual(s.Settings["gordon"], before) {
				t.Errorf("a refused edit changed the settings: %+v", s.Settings["gordon"])
			}
		})
	}
}

// TestUpdateProjectSettingsNeedsEveryField: the edit is a replacement,
// so the schema refuses one that leaves a field out.
func TestUpdateProjectSettingsNeedsEveryField(t *testing.T) {
	s := editStore()
	a := asOwner(t, s, `mutation { updateProjectSettings(project: "gordon", settings: {defaultAgent: "gpt-sol",
		defaultMode: DO, reviewers: [], concurrencySlots: 0}) { project } }`)
	const want = `Field "ProjectSettingsInput.fixSuggestions" of required type "Boolean!" was not provided.`
	if len(a.Errors) != 1 || a.Errors[0].Message != want || s.Reads["UpdateProjectSettings"] != 0 {
		t.Fatalf("answer %+v after %d writes, want the schema's refusal and no write", a, s.Reads["UpdateProjectSettings"])
	}
}

// TestUpdateProjectSettingsWithoutAnOwnerWritesNothing: a resolver that
// names no owner cannot record an editor, so the store refuses the edit.
func TestUpdateProjectSettingsWithoutAnOwnerWritesNothing(t *testing.T) {
	s := editStore()
	a := run(t, s, editGordon+`) { project } }`)
	if len(a.Errors) != 1 || s.Settings["gordon"].DefaultAgent != "gpt-sol" {
		t.Fatalf("answer %+v with settings %+v, want a refusal and no write", a, s.Settings["gordon"])
	}
}

// decode reads a's data into v.
func decode(t *testing.T, a answer, v any) {
	t.Helper()
	if err := json.Unmarshal(a.Data, v); err != nil {
		t.Fatalf("data %s: %v", a.Data, err)
	}
}

// TestProjectSettingsPageWithoutAProjectIsTheFirst: the page opened on
// no project shows the first configured one, and none when the
// configuration has no project.
func TestProjectSettingsPageWithoutAProjectIsTheFirst(t *testing.T) {
	wantData(t, run(t, editStore(), `{ projectSettings { project settings { defaultAgent } } }`),
		`{"projectSettings":{"project":"gordon","settings":{"defaultAgent":"gpt-sol"}}}`)
	none := &graph.Resolver{Store: editStore()}
	wantData(t, runResolver(t, none, `{ projectSettings { project } }`), `{"projectSettings":null}`)
}
