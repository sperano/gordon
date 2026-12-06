package apiv2

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

const testToken = "s3cret"

var testUpdated = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

// fakeSettings stores one project's settings; Update refuses any other
// project as the store does.
type fakeSettings struct {
	row     store.ProjectSettings
	err     error
	updated []store.ProjectSettings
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
		DefaultEffort: "medium", Reviewers: []string{"pr-challenger"}, ConcurrencySlots: 2, UpdatedAt: testUpdated}
}

func tokenFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func settingsAPI(t *testing.T, f *fakeSettings) *API {
	t.Helper()
	return New(&fakeSchema{}, testBuild).WithSettings(SettingsConfig{Store: f, Routing: routing(),
		TokenFile: tokenFile(t, testToken+"\n")})
}

func send(h http.Handler, method, path, auth, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const (
	settingsPath = "/v2/projects/gordon/settings"
	bearer       = "Bearer " + testToken
	seededBody   = `{"project":"gordon","default_agent":"claude-opus","default_mode":"do","default_effort":"medium",` +
		`"reviewers":["pr-challenger"],"concurrency_slots":2,"updated_at":"2026-12-06T10:00:00Z"}` + "\n"
	editBody = `{"default_agent":"claude-fable","default_mode":"discuss","default_effort":"",` +
		`"reviewers":["pr-challenger","idiomatic-go"],"concurrency_slots":0}`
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
	check(t, send(h, http.MethodGet, settingsPath, bearer, ""), http.StatusOK, seededBody)
	check(t, send(h, http.MethodGet, "/v2/projects/other/settings", bearer, ""), http.StatusNotFound,
		`{"error":"project has no settings"}`+"\n")
}

func TestSettingsGetWithoutReviewersAnswersAnEmptyList(t *testing.T) {
	row := seeded()
	row.Reviewers = nil
	rec := send(settingsAPI(t, &fakeSettings{row: row}).Handler(), http.MethodGet, settingsPath, bearer, "")
	if !strings.Contains(rec.Body.String(), `"reviewers":[]`) {
		t.Fatalf("body %q, want an empty reviewer list", rec.Body.String())
	}
}

func TestSettingsDatabaseFailure(t *testing.T) {
	h := settingsAPI(t, &fakeSettings{row: seeded(), err: errors.New("down")}).Handler()
	want := `{"error":"database unavailable"}` + "\n"
	check(t, send(h, http.MethodGet, settingsPath, bearer, ""), http.StatusServiceUnavailable, want)
	check(t, send(h, http.MethodPut, settingsPath, bearer, editBody), http.StatusServiceUnavailable, want)
}

func TestSettingsPut(t *testing.T) {
	f := &fakeSettings{row: seeded()}
	h := settingsAPI(t, f).Handler()
	rec := send(h, http.MethodPut, settingsPath, bearer, editBody)
	check(t, rec, http.StatusOK, `{"project":"gordon","default_agent":"claude-fable","default_mode":"discuss",`+
		`"default_effort":"","reviewers":["pr-challenger","idiomatic-go"],"concurrency_slots":0,`+
		`"updated_at":"2026-12-06T10:00:00Z"}`+"\n")
	want := []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-fable", DefaultMode: store.ModeDiscuss,
		Reviewers: []string{"pr-challenger", "idiomatic-go"}}}
	if !reflect.DeepEqual(f.updated, want) {
		t.Fatalf("stored %+v, want %+v", f.updated, want)
	}
	check(t, send(h, http.MethodPut, "/v2/projects/other/settings", bearer, editBody), http.StatusNotFound,
		`{"error":"project has no settings"}`+"\n")
}

func TestSettingsPutRefusals(t *testing.T) {
	cases := map[string]struct {
		body   string
		status int
		want   string
	}{
		"invalid agent": {strings.Replace(editBody, "claude-fable", "gpt", 1), http.StatusBadRequest,
			`invalid project settings: default_agent \"gpt\" is not a configured agent`},
		"missing field": {`{"default_agent":"claude-opus","default_mode":"do","default_effort":"","reviewers":[]}`,
			http.StatusBadRequest, "invalid body: concurrency_slots is required"},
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
			check(t, send(settingsAPI(t, f).Handler(), http.MethodPut, settingsPath, bearer, tc.body), tc.status,
				`{"error":"`+tc.want+`"}`+"\n")
			if len(f.updated) != 0 {
				t.Fatalf("a refused edit was stored: %+v", f.updated)
			}
		})
	}
}

func TestSettingsMissingFieldsInOrder(t *testing.T) {
	fields := []string{"default_agent", "default_mode", "default_effort", "reviewers", "concurrency_slots"}
	full := settingsEdit{DefaultAgent: new(string), DefaultMode: new(string), DefaultEffort: new(string),
		Reviewers: new([]string), ConcurrencySlots: new(int)}
	if got := full.missing(); got != "" {
		t.Fatalf("complete edit missing %q", got)
	}
	clears := []func(*settingsEdit){
		func(e *settingsEdit) { e.DefaultAgent = nil }, func(e *settingsEdit) { e.DefaultMode = nil },
		func(e *settingsEdit) { e.DefaultEffort = nil }, func(e *settingsEdit) { e.Reviewers = nil },
		func(e *settingsEdit) { e.ConcurrencySlots = nil },
	}
	for i, clear := range clears {
		e := full
		clear(&e)
		if got := e.missing(); got != fields[i] {
			t.Errorf("edit without %s missing %q", fields[i], got)
		}
	}
}

func TestSettingsAuthorization(t *testing.T) {
	h := settingsAPI(t, &fakeSettings{row: seeded()}).Handler()
	for name, auth := range map[string]string{"none": "", "wrong": "Bearer nope", "not bearer": "Basic " + testToken,
		"token with newline": bearer + "\n"} {
		rec := send(h, http.MethodGet, settingsPath, auth, "")
		check(t, rec, http.StatusUnauthorized, `{"error":"unauthorized"}`+"\n")
		if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
			t.Errorf("%s: WWW-Authenticate %q, want Bearer", name, got)
		}
	}
}

func TestSettingsBearerSchemeIsCaseInsensitive(t *testing.T) {
	h := settingsAPI(t, &fakeSettings{row: seeded()}).Handler()
	for _, scheme := range []string{"bearer ", "BEARER ", "bEaReR "} {
		check(t, send(h, http.MethodGet, settingsPath, scheme+testToken, ""), http.StatusOK, seededBody)
	}
}

func TestSettingsTokenFileUnusable(t *testing.T) {
	want := `{"error":"settings API not configured"}` + "\n"
	for name, path := range map[string]string{"missing": filepath.Join(t.TempDir(), "absent"),
		"empty": tokenFile(t, "\n")} {
		h := New(&fakeSchema{}, testBuild).WithSettings(SettingsConfig{Store: &fakeSettings{row: seeded()},
			Routing: routing(), TokenFile: path}).Handler()
		rec := send(h, http.MethodGet, settingsPath, "Bearer ", "")
		check(t, rec, http.StatusServiceUnavailable, want)
		if got := rec.Header().Get("WWW-Authenticate"); got != "" {
			t.Errorf("%s: WWW-Authenticate %q, want none", name, got)
		}
	}
}

func TestSettingsTokenRotates(t *testing.T) {
	path := tokenFile(t, testToken)
	h := New(&fakeSchema{}, testBuild).WithSettings(SettingsConfig{Store: &fakeSettings{row: seeded()},
		Routing: routing(), TokenFile: path}).Handler()
	if err := os.WriteFile(path, []byte("rotated"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(t, send(h, http.MethodGet, settingsPath, bearer, ""), http.StatusUnauthorized, `{"error":"unauthorized"}`+"\n")
	check(t, send(h, http.MethodGet, settingsPath, "Bearer rotated", ""), http.StatusOK, seededBody)
}

func TestSettingsNotConfigured(t *testing.T) {
	h := New(&fakeSchema{}, testBuild).Handler()
	check(t, send(h, http.MethodGet, settingsPath, bearer, ""), http.StatusServiceUnavailable,
		`{"error":"settings API not configured"}`+"\n")
}

func TestSettingsMethodNotAllowed(t *testing.T) {
	rec := send(settingsAPI(t, &fakeSettings{row: seeded()}).Handler(), http.MethodDelete, settingsPath, bearer, "")
	check(t, rec, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`+"\n")
	if got := rec.Header().Get("Allow"); got != "GET, HEAD, PUT" {
		t.Fatalf("Allow %q", got)
	}
}

// TestSettingsBusy: with every slot held, an authorized request answers
// busy, while one without the token is still refused as unauthorized:
// the token is checked before a slot is taken.
func TestSettingsBusy(t *testing.T) {
	a := settingsAPI(t, &fakeSettings{row: seeded()})
	for range maxSettingsRequests {
		a.settingsSlots <- struct{}{}
	}
	check(t, send(a.Handler(), http.MethodGet, settingsPath, bearer, ""), http.StatusServiceUnavailable,
		`{"error":"busy"}`+"\n")
	rec := send(a.Handler(), http.MethodGet, settingsPath, "Bearer nope", "")
	check(t, rec, http.StatusUnauthorized, `{"error":"unauthorized"}`+"\n")
	<-a.settingsSlots
	check(t, send(a.Handler(), http.MethodGet, settingsPath, bearer, ""), http.StatusOK, seededBody)
}
