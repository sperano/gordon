package webapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// settingsStore holds gordon's settings, written at stamp.
func settingsStore() *graphtest.Store {
	return &graphtest.Store{SettingsNow: stamp.Add(1), Settings: map[string]store.ProjectSettings{"gordon": {
		Project: "gordon", DefaultAgent: "claude-opus", DefaultMode: store.ModeDo, UpdatedAt: stamp}}}
}

const editSettings = `mutation { updateProjectSettings(project: "gordon", settings: {defaultAgent: "gpt-sol",
	defaultMode: DISCUSS, reviewers: [], concurrencySlots: 4, fixSuggestions: true}) { defaultAgent updatedBy } }`

// TestSettingsEditRecordsTheOwner: the API's owner, the one caller it
// answers, is the editor an edit of a project's settings records.
func TestSettingsEditRecordsTheOwner(t *testing.T) {
	s := settingsStore()
	rec := serve(newAPI(s, nil).Handler(), http.MethodPost, PathGraphQL, owner, query(editSettings))
	want := `{"data":{"updateProjectSettings":{"defaultAgent":"gpt-sol","updatedBy":"eric"}}}`
	if strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("answer %q, want %s", rec.Body.String(), want)
	}
	if got := s.Settings["gordon"]; got.UpdatedBy != owner || got.DefaultMode != store.ModeDiscuss || got.ConcurrencySlots != 4 {
		t.Fatalf("stored %+v, want eric's edit", got)
	}
	// Nobody else edits anything.
	wantRefusal(t, serve(newAPI(s, nil).Handler(), http.MethodPost, PathGraphQL, "mallory", query(editSettings)),
		http.StatusForbidden, ErrForbidden)
}

// TestSettingsAndOnboardingMistakesAreShown: what the owner can fix is
// answered as it is, never as a database failure.
func TestSettingsAndOnboardingMistakesAreShown(t *testing.T) {
	on := New(Config{Store: settingsStore(), Owner: owner, Routing: testRouting(), OnboardProject: "gordon"}).Handler()
	off := newAPI(settingsStore(), nil).Handler()
	cases := []struct {
		h           http.Handler
		query, want string
	}{
		{on, strings.Replace(editSettings, `"gpt-sol"`, `"nobody"`, 1),
			`invalid project settings: default_agent "nobody" is not a configured agent`},
		{on, strings.Replace(editSettings, `concurrencySlots: 4, fixSuggestions: true}`, `concurrencySlots: 4, fixSuggestions: true}, ifUpdatedAt: "2020-01-01T00:00:00Z"`, 1),
			"the settings were edited since you read them: reload, then edit again"},
		{on, `mutation { onboardProject(key: "k", project: {name: "Bad", existing: true}) { project } }`,
			"invalid new project: name must be 1 to 63 characters"},
		{off, `mutation { onboardProject(key: "k", project: {name: "courge", existing: true}) { project } }`,
			"the new-project form is off: the web mode names no onboarding project"},
	}
	for _, c := range cases {
		got := gqlMessages(t, serve(c.h, http.MethodPost, PathGraphQL, owner, query(c.query)))
		if len(got) != 1 || !strings.Contains(got[0], c.want) {
			t.Errorf("%s: errors %q, want one containing %q", c.query, got, c.want)
		}
	}
	// A project the worker has not seeded.
	empty := New(Config{Store: &graphtest.Store{}, Owner: owner, Routing: testRouting()}).Handler()
	if got := gqlMessages(t, serve(empty, http.MethodPost, PathGraphQL, owner, query(editSettings))); len(got) != 1 ||
		got[0] != "project has no settings yet: the worker seeds them when it starts" {
		t.Errorf("edit of unseeded settings: errors %q", got)
	}
}

// TestOnboardProjectThroughTheAPI: the form's mutation stores one
// create-task in the configured onboarding project.
func TestOnboardProjectThroughTheAPI(t *testing.T) {
	s := settingsStore()
	h := New(Config{Store: s, Owner: owner, Routing: testRouting(), OnboardProject: "gordon"}).Handler()
	rec := serve(h, http.MethodPost, PathGraphQL, owner, query(`mutation { onboardProject(key: "k",
		project: {name: "courge", visibility: "private", license: "none"}) { project command } }`))
	var a struct {
		Data struct {
			OnboardProject struct{ Project, Command string }
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil || a.Data.OnboardProject.Project != "gordon" {
		t.Fatalf("answer %q (%v), want the onboarding project gordon", rec.Body.String(), err)
	}
	if len(s.Commands) != 1 || s.Commands[0].Name != event.CommandCreateTask || s.Commands[0].Project != "gordon" ||
		s.Commands[0].NewTask.Title != "Onboard sperano/courge" {
		t.Fatalf("commands %+v, want one create-task in gordon", s.Commands)
	}
}
