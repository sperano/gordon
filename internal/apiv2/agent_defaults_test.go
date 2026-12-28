package apiv2

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// sessionsAPI is settingsAPI's with gordon's ask Session on claude-opus
// and a fan-out one on claude-fable.
func sessionsAPI(f *fakeSettings) http.Handler {
	cfg := routing()
	cfg.Projects = []profile.Project{{Name: "gordon",
		AskSession:     &profile.AskSession{Name: "ask-gordon", Variant: "claude-opus"},
		FanOutSessions: []profile.AskSession{{Name: "ask-gordon-fable", Variant: "claude-fable"}}}}
	return New(&fakeSchema{}, testBuild).WithOwner(testOwner).WithSettings(SettingsConfig{Store: f, Routing: cfg}).Handler()
}

// withAgents is editBody with fields added.
func withAgents(fields string) string {
	return strings.TrimSuffix(editBody, "}") + "," + fields + "}"
}

// TestSettingsSessionAgents: a GET answers the stored chat and planning
// agents; a PUT with both sets them ("" following the global ones), one
// with neither keeps them (nil), and one with only one of them, or an
// agent no Session of the project runs, is refused with nothing written.
func TestSettingsSessionAgents(t *testing.T) {
	row := seeded()
	row.SessionAgents = &store.SessionAgents{Chat: "claude-fable"}
	f := &fakeSettings{row: row}
	h := sessionsAPI(f)
	rec := send(h, http.MethodGet, settingsPath, testOwner, "")
	if !strings.Contains(rec.Body.String(), `"chat_agent":"claude-fable","plan_agent":""`) {
		t.Fatalf("answer %s, want the stored agents", rec.Body)
	}
	rec = send(h, http.MethodPut, settingsPath, testOwner, withAgents(`"chat_agent":"","plan_agent":"claude-opus"`))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"chat_agent":"","plan_agent":"claude-opus"`) {
		t.Fatalf("answer %d %s, want the new agents", rec.Code, rec.Body)
	}
	if got := f.updated[0].SessionAgents; got == nil || *got != (store.SessionAgents{Plan: "claude-opus"}) {
		t.Fatalf("stored %+v, want the planning agent alone", got)
	}
	if rec := send(h, http.MethodPut, settingsPath, testOwner, editBody); rec.Code != http.StatusOK || f.updated[1].SessionAgents != nil {
		t.Fatalf("answer %d, stored %+v, want the agents kept", rec.Code, f.updated[1].SessionAgents)
	}
	for body, want := range map[string]string{
		withAgents(`"chat_agent":"claude-fable"`): "invalid body: plan_agent is required",
		withAgents(`"plan_agent":"claude-fable"`): "invalid body: chat_agent is required",
		withAgents(`"chat_agent":"claude-sonnet","plan_agent":""`): `invalid project settings: chat_agent \"claude-sonnet\": ` +
			`no ask Session of gordon runs it (it runs [\"claude-opus\" \"claude-fable\"])`,
	} {
		check(t, send(h, http.MethodPut, settingsPath, testOwner, body), http.StatusBadRequest, `{"error":"`+want+`"}`+"\n")
	}
	if len(f.updated) != 2 {
		t.Fatalf("refused edits wrote %+v", f.updated[2:])
	}
}

// TestGlobalSettingsAgentDefaults: a GET answers the stored default
// agents; a PUT with all three sets them, one with none keeps them, and
// a partial set or an agent the configuration lacks is refused with
// nothing written.
func TestGlobalSettingsAgentDefaults(t *testing.T) {
	f := &fakeSettings{global: store.GlobalSettings{AutoMerge: true, UpdatedAt: testUpdated,
		Agents: &store.AgentDefaults{Implementation: "claude-opus"}}}
	h := settingsAPI(t, f).Handler()
	rec := send(h, http.MethodGet, globalSettingsPath, testOwner, "")
	if !strings.Contains(rec.Body.String(), `"default_agent":"claude-opus","chat_agent":"","plan_agent":""`) {
		t.Fatalf("answer %s, want the stored agents", rec.Body)
	}
	rec = send(h, http.MethodPut, globalSettingsPath, testOwner,
		`{"auto_merge":true,"default_agent":"","chat_agent":"claude-fable","plan_agent":"claude-opus"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(),
		`"default_agent":"","chat_agent":"claude-fable","plan_agent":"claude-opus"`) {
		t.Fatalf("answer %d %s, want the new agents", rec.Code, rec.Body)
	}
	want := &store.AgentDefaults{SessionAgents: store.SessionAgents{Chat: "claude-fable", Plan: "claude-opus"}}
	if got := f.globalUpdated[0].Agents; !reflect.DeepEqual(got, want) {
		t.Fatalf("stored %+v, want %+v", got, want)
	}
	if rec := send(h, http.MethodPut, globalSettingsPath, testOwner, `{"auto_merge":false}`); rec.Code != http.StatusOK ||
		f.globalUpdated[1].Agents != nil {
		t.Fatalf("answer %d, stored %+v, want the agents kept", rec.Code, f.globalUpdated[1].Agents)
	}
	for body, want := range map[string]string{
		`{"auto_merge":true,"chat_agent":"claude-fable","plan_agent":""}`: "invalid body: default_agent is required",
		`{"auto_merge":true,"default_agent":"","plan_agent":""}`:          "invalid body: chat_agent is required",
		`{"auto_merge":true,"default_agent":"","chat_agent":""}`:          "invalid body: plan_agent is required",
		`{"auto_merge":true,"default_agent":"retired","chat_agent":"","plan_agent":""}`: `invalid global settings: ` +
			`default_agent \"retired\" is not a configured agent`,
	} {
		check(t, send(h, http.MethodPut, globalSettingsPath, testOwner, body), http.StatusBadRequest,
			`{"error":"`+want+`"}`+"\n")
	}
	if len(f.globalUpdated) != 2 {
		t.Fatalf("refused edits wrote %+v", f.globalUpdated[2:])
	}
}
