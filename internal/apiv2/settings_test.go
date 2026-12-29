package apiv2

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// testOwner is the configured owner, the only accepted caller.
const testOwner = "eric"

var testUpdated = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

// fakeSettings stores one project's settings; Update refuses any other
// project as the store does.
type fakeSettings struct {
	row     store.ProjectSettings
	err     error
	updated []store.ProjectSettings
	// global is the global settings' row; globalUpdated its edits.
	global        store.GlobalSettings
	globalUpdated []store.GlobalSettings
}

func (f *fakeSettings) GlobalSettings(context.Context) (store.GlobalSettings, error) {
	if f.err != nil {
		return store.GlobalSettings{}, f.err
	}
	return f.global, nil
}

func (f *fakeSettings) UpdateGlobalSettings(_ context.Context, g store.GlobalSettings) (store.GlobalSettings, error) {
	if f.err != nil {
		return store.GlobalSettings{}, f.err
	}
	f.globalUpdated = append(f.globalUpdated, g)
	g.UpdatedAt = testUpdated
	f.global = g
	return g, nil
}

func (f *fakeSettings) ProjectSettings(_ context.Context, project string) (store.ProjectSettings, error) {
	if f.err != nil {
		return store.ProjectSettings{}, f.err
	}
	if project != f.row.Project {
		return store.ProjectSettings{}, store.ErrNoProjectSettings
	}
	return f.row, nil
}

func (f *fakeSettings) UpdateProjectSettings(_ context.Context, p store.ProjectSettings) (store.ProjectSettings, error) {
	if f.err != nil {
		return store.ProjectSettings{}, f.err
	}
	if p.Project != f.row.Project {
		return store.ProjectSettings{}, store.ErrNoProjectSettings
	}
	f.updated = append(f.updated, p)
	p.UpdatedAt = testUpdated
	f.row = p
	return p, nil
}

func (f *fakeSettings) UpdateProjectSettingsPreservingColor(ctx context.Context, p store.ProjectSettings) (store.ProjectSettings, error) {
	p.Color = f.row.Color
	return f.UpdateProjectSettings(ctx, p)
}

func routing() profile.Config {
	return profile.Config{
		Runners:        map[string]profile.Runner{"claude-code": {Efforts: []string{"medium", "high"}}},
		Variants:       map[string]profile.Variant{"claude-opus": {Runner: "claude-code"}, "claude-fable": {Runner: "claude-code"}},
		CommonReviewer: []profile.Reviewer{{Name: "pr-challenger"}},
		StackReviewers: map[string]profile.Reviewer{"go-service": {Name: "idiomatic-go"}},
	}
}

func seeded() store.ProjectSettings {
	return store.ProjectSettings{Project: "gordon", DefaultAgent: "claude-opus", DefaultMode: store.ModeDo,
		DefaultEffort: "medium", Reviewers: []string{"pr-challenger"}, ConcurrencySlots: 2, FixSuggestions: true,
		UpdatedAt: testUpdated}
}

func settingsAPI(t *testing.T, f *fakeSettings) *API {
	t.Helper()
	return New(&fakeSchema{}, testBuild).WithOwner(testOwner).WithSettings(SettingsConfig{Store: f, Routing: routing()})
}

// send sends a request as user, without the identity header when "".
func send(h http.Handler, method, path, user, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != "" {
		req.Header.Set(HeaderUsername, user)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const (
	settingsPath = "/v2/projects/gordon/settings"
	seededBody   = `{"project":"gordon","color":"","default_agent":"claude-opus","default_mode":"do","default_effort":"medium",` +
		`"reviewers":["pr-challenger"],"concurrency_slots":2,"fix_suggestions":true,"auto_merge":null,"default_cores":"","default_memory":"","chat_agent":"","plan_agent":"","updated_at":"2026-12-06T10:00:00Z",` +
		`"updated_by":""}` + "\n"
	editBody = `{"default_agent":"claude-fable","default_mode":"ask","default_effort":"",` +
		`"reviewers":["pr-challenger","idiomatic-go"],"concurrency_slots":0,"fix_suggestions":false,"auto_merge":false}`
)

func check(t *testing.T, rec *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if rec.Code != status || rec.Body.String() != body {
		t.Fatalf("answer %d %q, want %d %q", rec.Code, rec.Body.String(), status, body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type %q, want application/json", ct)
	}
}

func TestSettingsGet(t *testing.T) {
	h := settingsAPI(t, &fakeSettings{row: seeded()}).Handler()
	check(t, send(h, http.MethodGet, settingsPath, testOwner, ""), http.StatusOK, seededBody)
	check(t, send(h, http.MethodGet, "/v2/projects/other/settings", testOwner, ""), http.StatusNotFound,
		`{"error":"project has no settings"}`+"\n")
}

// TestSettingsGetStoredDefaults: the answer carries the project's stored
// cores and memory defaults, each under its own field.
func TestSettingsGetStoredDefaults(t *testing.T) {
	row := seeded()
	row.Resources = &store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"}
	want := strings.Replace(seededBody, `"default_cores":"","default_memory":""`,
		`"default_cores":"cores:8","default_memory":"memory:16"`, 1)
	check(t, send(settingsAPI(t, &fakeSettings{row: row}).Handler(), http.MethodGet, settingsPath, testOwner, ""),
		http.StatusOK, want)
}

func TestSettingsGetWithoutReviewersAnswersAnEmptyList(t *testing.T) {
	row := seeded()
	row.Reviewers = nil
	rec := send(settingsAPI(t, &fakeSettings{row: row}).Handler(), http.MethodGet, settingsPath, testOwner, "")
	if !strings.Contains(rec.Body.String(), `"reviewers":[]`) {
		t.Fatalf("body %q, want an empty reviewer list", rec.Body.String())
	}
}

func TestSettingsDatabaseFailure(t *testing.T) {
	h := settingsAPI(t, &fakeSettings{row: seeded(), err: errors.New("down")}).Handler()
	want := `{"error":"database unavailable"}` + "\n"
	check(t, send(h, http.MethodGet, settingsPath, testOwner, ""), http.StatusServiceUnavailable, want)
	check(t, send(h, http.MethodPut, settingsPath, testOwner, editBody), http.StatusServiceUnavailable, want)
}

func TestSettingsPut(t *testing.T) {
	f := &fakeSettings{row: seeded()}
	h := settingsAPI(t, f).Handler()
	rec := send(h, http.MethodPut, settingsPath, testOwner, editBody)
	check(t, rec, http.StatusOK, `{"project":"gordon","color":"","default_agent":"claude-fable","default_mode":"ask",`+
		`"default_effort":"","reviewers":["pr-challenger","idiomatic-go"],"concurrency_slots":0,`+
		`"fix_suggestions":false,"auto_merge":false,"default_cores":"","default_memory":"","chat_agent":"","plan_agent":"","updated_at":"2026-12-06T10:00:00Z","updated_by":"eric"}`+"\n")
	want := []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-fable", DefaultMode: store.ModeAsk,
		Reviewers: []string{"pr-challenger", "idiomatic-go"}, AutoMerge: new(false), UpdatedBy: testOwner}}
	if !reflect.DeepEqual(f.updated, want) {
		t.Fatalf("stored %+v, want %+v", f.updated, want)
	}
	// The flag turned off goes back on; auto merge null follows the
	// global setting.
	on := strings.Replace(editBody, `"fix_suggestions":false`, `"fix_suggestions":true`, 1)
	on = strings.Replace(on, `"auto_merge":false`, `"auto_merge":null`, 1)
	check(t, send(h, http.MethodPut, settingsPath, testOwner, on), http.StatusOK,
		`{"project":"gordon","color":"","default_agent":"claude-fable","default_mode":"ask",`+
			`"default_effort":"","reviewers":["pr-challenger","idiomatic-go"],"concurrency_slots":0,`+
			`"fix_suggestions":true,"auto_merge":null,"default_cores":"","default_memory":"","chat_agent":"","plan_agent":"","updated_at":"2026-12-06T10:00:00Z","updated_by":"eric"}`+"\n")
	want[0].FixSuggestions, want[0].AutoMerge = true, nil
	if got := f.updated[len(f.updated)-1]; !reflect.DeepEqual(got, want[0]) {
		t.Fatalf("stored %+v, want %+v", got, want[0])
	}
	check(t, send(h, http.MethodPut, "/v2/projects/other/settings", testOwner, editBody), http.StatusNotFound,
		`{"error":"project has no settings"}`+"\n")
}

func TestSettingsPutAssignsAndPreservesColor(t *testing.T) {
	row := seeded()
	row.Color = "green"
	f := &fakeSettings{row: row}
	h := settingsAPI(t, f).Handler()
	if rec := send(h, http.MethodPut, settingsPath, testOwner, editBody); rec.Code != http.StatusOK || f.row.Color != "green" {
		t.Fatalf("legacy PUT = %d, stored color %q; want green", rec.Code, f.row.Color)
	}
	withColor := strings.Replace(editBody, "{", `{"color":"blue",`, 1)
	if rec := send(h, http.MethodPut, settingsPath, testOwner, withColor); rec.Code != http.StatusOK || f.row.Color != "blue" {
		t.Fatalf("color PUT = %d, stored color %q; want blue", rec.Code, f.row.Color)
	}
	clearColor := strings.Replace(editBody, "{", `{"color":"",`, 1)
	rec := send(h, http.MethodPut, settingsPath, testOwner, clearColor)
	check(t, rec, http.StatusOK, `{"project":"gordon","color":"","default_agent":"claude-fable","default_mode":"ask",`+
		`"default_effort":"","reviewers":["pr-challenger","idiomatic-go"],"concurrency_slots":0,`+
		`"fix_suggestions":false,"auto_merge":false,"default_cores":"","default_memory":"","chat_agent":"","plan_agent":"","updated_at":"2026-12-06T10:00:00Z","updated_by":"eric"}`+"\n")
	if f.row.Color != "" {
		t.Fatalf("clear color PUT stored %q; want empty", f.row.Color)
	}
}

func TestSettingsPutRefusals(t *testing.T) {
	cases := map[string]struct {
		body   string
		status int
		want   string
	}{
		"invalid agent": {strings.Replace(editBody, "claude-fable", "gpt", 1), http.StatusBadRequest,
			`invalid project settings: default_agent \"gpt\" is not a configured agent`},
		"removed discuss mode": {strings.Replace(editBody, `"default_mode":"ask"`, `"default_mode":"discuss"`, 1),
			http.StatusBadRequest, `invalid project settings: default_mode \"discuss\": want one of [ask do]`},
		"invalid color": {strings.Replace(editBody, "{", `{"color":"red",`, 1), http.StatusBadRequest,
			`invalid project settings: color \"red\": want a lowercase #rrggbb or one of [\"violet\" \"teal\" \"orange\" \"pink\" \"blue\" \"green\"]`},
		"missing field": {`{"default_agent":"claude-opus","default_mode":"do","default_effort":"","reviewers":[]}`,
			http.StatusBadRequest, "invalid body: concurrency_slots is required"},
		"missing flag": {strings.Replace(editBody, `,"fix_suggestions":false`, "", 1),
			http.StatusBadRequest, "invalid body: fix_suggestions is required"},
		"missing auto merge": {strings.Replace(editBody, `,"auto_merge":false`, "", 1),
			http.StatusBadRequest, "invalid body: auto_merge is required"},
		"auto merge not a boolean": {strings.Replace(editBody, `"auto_merge":false`, `"auto_merge":"on"`, 1),
			http.StatusBadRequest, "invalid body: json: cannot unmarshal string into Go value of type bool"},
		"null field": {strings.Replace(editBody, `"reviewers":["pr-challenger","idiomatic-go"]`, `"reviewers":null`, 1),
			http.StatusBadRequest, "invalid body: reviewers is required"},
		"unknown field": {strings.Replace(editBody, "{", `{"project":"x",`, 1), http.StatusBadRequest,
			`invalid body: json: unknown field \"project\"`},
		"trailing content": {editBody + "{}", http.StatusBadRequest,
			"invalid body: content after the JSON object"},
		"not JSON": {"nope", http.StatusBadRequest,
			"invalid body: invalid character 'o' in literal null (expecting 'u')"},
		"too large after a valid object": {editBody + strings.Repeat(" ", maxSettingsBody),
			http.StatusRequestEntityTooLarge, "body too large"},
		"too large": {`{"default_agent":"` + strings.Repeat("a", maxSettingsBody) + `"}`,
			http.StatusRequestEntityTooLarge, "body too large"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fakeSettings{row: seeded()}
			check(t, send(settingsAPI(t, f).Handler(), http.MethodPut, settingsPath, testOwner, tc.body), tc.status,
				`{"error":"`+tc.want+`"}`+"\n")
			if len(f.updated) != 0 {
				t.Fatalf("a refused edit was stored: %+v", f.updated)
			}
		})
	}
}

func TestSettingsMissingFieldsInOrder(t *testing.T) {
	fields := []string{"default_agent", "default_mode", "default_effort", "reviewers", "concurrency_slots",
		"fix_suggestions", "auto_merge"}
	full := settingsEdit{DefaultAgent: new(string), DefaultMode: new(string), DefaultEffort: new(string),
		Reviewers: new([]string), ConcurrencySlots: new(int), FixSuggestions: new(bool), AutoMerge: nullBool{Set: true}}
	if got := full.missing(); got != "" {
		t.Fatalf("complete edit missing %q", got)
	}
	clears := []func(*settingsEdit){
		func(e *settingsEdit) { e.DefaultAgent = nil }, func(e *settingsEdit) { e.DefaultMode = nil },
		func(e *settingsEdit) { e.DefaultEffort = nil }, func(e *settingsEdit) { e.Reviewers = nil },
		func(e *settingsEdit) { e.ConcurrencySlots = nil }, func(e *settingsEdit) { e.FixSuggestions = nil },
		func(e *settingsEdit) { e.AutoMerge = nullBool{} },
	}
	for i, clear := range clears {
		e := full
		clear(&e)
		if got := e.missing(); got != fields[i] {
			t.Errorf("edit without %s missing %q", fields[i], got)
		}
	}
}

// TestSettingsIdentity: only the owner reaches the routes; a refused
// caller neither reads nor writes the store.
func TestSettingsIdentity(t *testing.T) {
	f := &fakeSettings{row: seeded()}
	h := settingsAPI(t, f).Handler()
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		check(t, send(h, method, settingsPath, "", editBody), http.StatusUnauthorized,
			`{"error":"no authenticated identity"}`+"\n")
		check(t, send(h, method, settingsPath, "mallory", editBody), http.StatusForbidden, `{"error":"forbidden"}`+"\n")
		check(t, send(h, method, settingsPath, "Eric", editBody), http.StatusForbidden, `{"error":"forbidden"}`+"\n")
	}
	if len(f.updated) != 0 {
		t.Fatalf("a refused caller's edit was stored: %+v", f.updated)
	}
}

func TestSettingsNotConfigured(t *testing.T) {
	h := New(&fakeSchema{}, testBuild).WithOwner(testOwner).Handler()
	check(t, send(h, http.MethodGet, settingsPath, testOwner, ""), http.StatusServiceUnavailable,
		`{"error":"settings API not configured"}`+"\n")
}

func TestSettingsMethodNotAllowed(t *testing.T) {
	rec := send(settingsAPI(t, &fakeSettings{row: seeded()}).Handler(), http.MethodDelete, settingsPath, testOwner, "")
	check(t, rec, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`+"\n")
	if got := rec.Header().Get("Allow"); got != "GET, HEAD, PUT" {
		t.Fatalf("Allow %q", got)
	}
}

// TestSettingsBusy: with every slot held, the owner's request answers
// busy, while one without an identity is still refused: the identity is
// checked before a slot is taken.
func TestSettingsBusy(t *testing.T) {
	a := settingsAPI(t, &fakeSettings{row: seeded()})
	for range maxSettingsRequests {
		a.settingsSlots <- struct{}{}
	}
	check(t, send(a.Handler(), http.MethodGet, settingsPath, testOwner, ""), http.StatusServiceUnavailable,
		`{"error":"busy"}`+"\n")
	check(t, send(a.Handler(), http.MethodGet, settingsPath, "", ""), http.StatusUnauthorized,
		`{"error":"no authenticated identity"}`+"\n")
	<-a.settingsSlots
	check(t, send(a.Handler(), http.MethodGet, settingsPath, testOwner, ""), http.StatusOK, seededBody)
}
