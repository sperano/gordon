package graph_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

const sessionQuery = `{ globalChat { id session { templates { name variant model } chosen { name model }
	running { name model } switching updatedAt } } }`

// managedResolver serves the global chat with two templates.
func managedResolver(s graph.Store) *graph.Resolver {
	routing := testRouting()
	routing.GlobalSession = &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat"},
		Templates: []profile.SessionTemplate{
			{Name: "claude", Variant: "claude-opus", Spec: json.RawMessage(`{"worker":{"type":"claude-code"}}`)},
			{Name: "codex", Variant: "gpt-sol", Spec: json.RawMessage(`{"worker":{"type":"codex"}}`)}}}
	return &graph.Resolver{Store: s, Routing: routing, Owner: "eric"}
}

const templatesJSON = `"templates":[{"name":"claude","variant":"claude-opus","model":"claude-opus-5-5[1m]"},` +
	`{"name":"codex","variant":"gpt-sol","model":"gpt-5.6-sol"}]`

// TestGlobalChatSessionUnmanaged: a Session deployed with Kelos has no
// session part, and its row is not read.
func TestGlobalChatSessionUnmanaged(t *testing.T) {
	s := globalChatStore()
	s.Fail = map[string]error{"GlobalSessionState": errors.New("unexpected read")}
	wantData(t, run(t, s, `{ globalChat { session { switching } } }`), `{"globalChat":{"session":null}}`)
}

// TestGlobalChatSessionBeforeAnyChoice: the first template is chosen,
// none is seen running yet, so the chat is switching.
func TestGlobalChatSessionBeforeAnyChoice(t *testing.T) {
	wantData(t, runResolver(t, managedResolver(globalChatStore()), sessionQuery),
		`{"globalChat":{"id":"1000004","session":{`+templatesJSON+`,"chosen":{"name":"claude","model":"claude-opus-5-5[1m]"},`+
			`"running":null,"switching":true,"updatedAt":null}}}`)
}

// TestGlobalChatSessionRunning: the model in use is the running
// template's, and a newer choice shows as switching.
func TestGlobalChatSessionRunning(t *testing.T) {
	s := globalChatStore()
	at := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	s.Global = store.GlobalSession{Template: "codex", Revision: 2, UpdatedAt: at, Running: true,
		RunningTemplate: "claude", RunningRevision: 1}
	wantData(t, runResolver(t, managedResolver(s), sessionQuery),
		`{"globalChat":{"id":"1000004","session":{`+templatesJSON+`,"chosen":{"name":"codex","model":"gpt-5.6-sol"},`+
			`"running":{"name":"claude","model":"claude-opus-5-5[1m]"},"switching":true,`+
			`"updatedAt":"2026-12-14T18:00:00Z"}}}`)
	s.Global.RunningTemplate, s.Global.RunningRevision = "codex", 2
	wantData(t, runResolver(t, managedResolver(s), `{ globalChat { session { running { name } switching } } }`),
		`{"globalChat":{"session":{"running":{"name":"codex"},"switching":false}}}`)
	s.Global.RunningTemplate = "dropped"
	wantData(t, runResolver(t, managedResolver(s), `{ globalChat { session { running { name } } } }`),
		`{"globalChat":{"session":{"running":null}}}`)
}

func TestGlobalChatSessionReadFailure(t *testing.T) {
	s := globalChatStore()
	s.Fail = map[string]error{"GlobalSessionState": errors.New("db down")}
	wantError(t, runResolver(t, managedResolver(s), `{ globalChat { id } }`), "db down", `null`)
}

// TestSetGlobalChatTemplate records the owner's choice and answers the
// chat as it now is.
func TestSetGlobalChatTemplate(t *testing.T) {
	s := globalChatStore()
	s.SettingsNow = time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	wantData(t, runResolver(t, managedResolver(s),
		`mutation { setGlobalChatTemplate(template: "codex") { session { chosen { name } switching updatedAt } } }`),
		`{"setGlobalChatTemplate":{"session":{"chosen":{"name":"codex"},"switching":true,"updatedAt":"2026-12-14T18:00:00Z"}}}`)
	if s.Global.Template != "codex" || s.Global.UpdatedBy != "eric" || s.Global.Revision != 1 {
		t.Fatalf("recorded %+v", s.Global)
	}
}

func TestSetGlobalChatTemplateRefusals(t *testing.T) {
	const mutation = `mutation { setGlobalChatTemplate(template: "gemini") { id } }`
	s := globalChatStore()
	wantError(t, runResolver(t, managedResolver(s), mutation), `no such global chat template: "gemini"`, `null`)
	wantError(t, run(t, s, `mutation { setGlobalChatTemplate(template: "claude") { id } }`),
		"the global chat's Session has no templates: it is deployed with Kelos", `null`)
	if s.Reads["SetGlobalSessionTemplate"] != 0 {
		t.Fatal("a refused choice was written")
	}
	s.Fail = map[string]error{"SetGlobalSessionTemplate": errors.New("db down")}
	wantError(t, runResolver(t, managedResolver(s), `mutation { setGlobalChatTemplate(template: "codex") { id } }`),
		"db down", `null`)
}

// TestSetGlobalChatTemplateAlreadyChosen: the template chosen already,
// the configuration's first while none was stored, is not written
// again: no revision, so no replace.
func TestSetGlobalChatTemplateAlreadyChosen(t *testing.T) {
	s := globalChatStore()
	wantData(t, runResolver(t, managedResolver(s),
		`mutation { setGlobalChatTemplate(template: "claude") { session { chosen { name } } } }`),
		`{"setGlobalChatTemplate":{"session":{"chosen":{"name":"claude"}}}}`)
	if s.Reads["SetGlobalSessionTemplate"] != 0 || s.Global.Revision != 0 {
		t.Fatalf("the first template, chosen by default, was written again: %+v", s.Global)
	}
}

func TestSetGlobalChatTemplateStateReadFailure(t *testing.T) {
	s := globalChatStore()
	s.Fail = map[string]error{"GlobalSessionState": errors.New("db down")}
	wantError(t, runResolver(t, managedResolver(s), `mutation { setGlobalChatTemplate(template: "codex") { id } }`),
		"db down", `null`)
	if s.Reads["SetGlobalSessionTemplate"] != 0 {
		t.Fatal("a choice was written without reading the current one")
	}
}
