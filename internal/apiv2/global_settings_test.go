package apiv2

import (
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

const globalSettingsPath = "/v2/settings"

func TestGlobalSettingsGet(t *testing.T) {
	f := &fakeSettings{global: store.GlobalSettings{AutoMerge: true, UpdatedAt: testUpdated}}
	check(t, send(settingsAPI(t, f).Handler(), http.MethodGet, globalSettingsPath, testOwner, ""), http.StatusOK,
		`{"auto_merge":true,"default_cores":"","default_memory":"","accounts":{},"default_agent":"","chat_agent":"","plan_agent":"","updated_at":"2026-12-06T10:00:00Z","updated_by":""}`+"\n")
}

// TestGlobalSettingsGetStoredDefaults: the answer carries the stored
// cores and memory defaults, each under its own field.
func TestGlobalSettingsGetStoredDefaults(t *testing.T) {
	f := &fakeSettings{global: store.GlobalSettings{AutoMerge: true, UpdatedAt: testUpdated,
		Resources: &store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"}}}
	check(t, send(settingsAPI(t, f).Handler(), http.MethodGet, globalSettingsPath, testOwner, ""), http.StatusOK,
		`{"auto_merge":true,"default_cores":"cores:8","default_memory":"memory:16","accounts":{},"default_agent":"","chat_agent":"","plan_agent":"","updated_at":"2026-12-06T10:00:00Z",`+
			`"updated_by":""}`+"\n")
}

func TestGlobalSettingsPut(t *testing.T) {
	f := &fakeSettings{global: store.GlobalSettings{AutoMerge: true}}
	h := settingsAPI(t, f).Handler()
	check(t, send(h, http.MethodPut, globalSettingsPath, testOwner, `{"auto_merge":false}`), http.StatusOK,
		`{"auto_merge":false,"default_cores":"","default_memory":"","accounts":{},"default_agent":"","chat_agent":"","plan_agent":"","updated_at":"2026-12-06T10:00:00Z","updated_by":"eric"}`+"\n")
	want := []store.GlobalSettings{{AutoMerge: false, UpdatedBy: testOwner}}
	if !reflect.DeepEqual(f.globalUpdated, want) {
		t.Fatalf("stored %+v, want %+v", f.globalUpdated, want)
	}
}

func TestGlobalSettingsPutRefusals(t *testing.T) {
	cases := map[string]struct {
		body   string
		status int
		want   string
	}{
		"missing":       {`{}`, http.StatusBadRequest, "invalid body: auto_merge is required"},
		"null":          {`{"auto_merge":null}`, http.StatusBadRequest, "invalid body: auto_merge is required"},
		"unknown field": {`{"auto_merge":true,"x":1}`, http.StatusBadRequest, `invalid body: json: unknown field \"x\"`},
		"too large": {`{"auto_merge":true}` + strings.Repeat(" ", maxSettingsBody), http.StatusRequestEntityTooLarge,
			"body too large"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fakeSettings{}
			check(t, send(settingsAPI(t, f).Handler(), http.MethodPut, globalSettingsPath, testOwner, tc.body), tc.status,
				`{"error":"`+tc.want+`"}`+"\n")
			if len(f.globalUpdated) != 0 {
				t.Fatalf("a refused edit was stored: %+v", f.globalUpdated)
			}
		})
	}
}

func TestGlobalSettingsDatabaseFailure(t *testing.T) {
	h := settingsAPI(t, &fakeSettings{err: errors.New("down")}).Handler()
	want := `{"error":"database unavailable"}` + "\n"
	check(t, send(h, http.MethodGet, globalSettingsPath, testOwner, ""), http.StatusServiceUnavailable, want)
	check(t, send(h, http.MethodPut, globalSettingsPath, testOwner, `{"auto_merge":true}`), http.StatusServiceUnavailable, want)
}

// TestGlobalSettingsIdentity: only the owner reaches the route; a refused
// caller writes nothing.
func TestGlobalSettingsIdentity(t *testing.T) {
	f := &fakeSettings{}
	h := settingsAPI(t, f).Handler()
	check(t, send(h, http.MethodPut, globalSettingsPath, "", `{"auto_merge":true}`), http.StatusUnauthorized,
		`{"error":"no authenticated identity"}`+"\n")
	check(t, send(h, http.MethodPut, globalSettingsPath, "mallory", `{"auto_merge":true}`), http.StatusForbidden,
		`{"error":"forbidden"}`+"\n")
	if len(f.globalUpdated) != 0 {
		t.Fatalf("a refused caller's edit was stored: %+v", f.globalUpdated)
	}
}

func TestGlobalSettingsNotConfiguredMethodAndBusy(t *testing.T) {
	h := New(&fakeSchema{}, testBuild).WithOwner(testOwner).Handler()
	check(t, send(h, http.MethodGet, globalSettingsPath, testOwner, ""), http.StatusServiceUnavailable,
		`{"error":"settings API not configured"}`+"\n")
	a := settingsAPI(t, &fakeSettings{})
	rec := send(a.Handler(), http.MethodDelete, globalSettingsPath, testOwner, "")
	check(t, rec, http.StatusMethodNotAllowed, `{"error":"method not allowed"}`+"\n")
	if got := rec.Header().Get("Allow"); got != "GET, HEAD, PUT" {
		t.Fatalf("Allow %q", got)
	}
	for range maxSettingsRequests {
		a.settingsSlots <- struct{}{}
	}
	check(t, send(a.Handler(), http.MethodGet, globalSettingsPath, testOwner, ""), http.StatusServiceUnavailable,
		`{"error":"busy"}`+"\n")
}

// accountsRouting is routing() whose claude-code runner lists primary,
// its default, and secondary.
func accountsRouting() profile.Config {
	cfg := routing()
	cfg.Runners = map[string]profile.Runner{"claude-code": {Efforts: []string{"medium", "high"},
		Accounts:       map[string]string{"primary": "claude-oauth-primary", "secondary": "claude-oauth-secondary"},
		DefaultAccount: "primary"}}
	return cfg
}

// accountsAPI is settingsAPI under accountsRouting.
func accountsAPI(f *fakeSettings) http.Handler {
	return New(&fakeSchema{}, testBuild).WithOwner(testOwner).WithSettings(SettingsConfig{Store: f,
		Routing: accountsRouting()}).Handler()
}

// TestGlobalSettingsAccounts: a GET answers the stored accounts'
// settings; a PUT with accounts replaces them, enabled defaulting to on.
func TestGlobalSettingsAccounts(t *testing.T) {
	f := &fakeSettings{global: store.GlobalSettings{AutoMerge: true, UpdatedAt: testUpdated,
		Accounts: route.AccountSettings{"secondary": {}}}}
	h := accountsAPI(f)
	check(t, send(h, http.MethodGet, globalSettingsPath, testOwner, ""), http.StatusOK,
		`{"auto_merge":true,"default_cores":"","default_memory":"","accounts":{"secondary":{"enabled":false}},`+
			`"default_agent":"","chat_agent":"","plan_agent":"","updated_at":"2026-12-06T10:00:00Z","updated_by":""}`+"\n")
	check(t, send(h, http.MethodPut, globalSettingsPath, testOwner,
		`{"auto_merge":true,"accounts":{"secondary":{"enabled_until":"2027-01-31"}}}`), http.StatusOK,
		`{"auto_merge":true,"default_cores":"","default_memory":"","accounts":{"secondary":{"enabled":true,`+
			`"enabled_until":"2027-01-31"}},"default_agent":"","chat_agent":"","plan_agent":"","updated_at":"2026-12-06T10:00:00Z","updated_by":"eric"}`+"\n")
	want := []store.GlobalSettings{{AutoMerge: true, UpdatedBy: testOwner,
		Accounts: route.AccountSettings{"secondary": {Enabled: true, EnabledUntil: "2027-01-31"}}}}
	if !reflect.DeepEqual(f.globalUpdated, want) {
		t.Fatalf("stored %+v, want %+v", f.globalUpdated, want)
	}
}

// TestGlobalSettingsAccountRefusals: an account no runner lists, the
// default account turned off and a bad date are refused 400 with the
// check's message, and nothing is stored.
func TestGlobalSettingsAccountRefusals(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"unknown": {`{"auto_merge":true,"accounts":{"tertiary":{"enabled":false}}}`,
			`invalid account settings: account \"tertiary\": no runner lists it`},
		"default off": {`{"auto_merge":true,"accounts":{"primary":{"enabled":false}}}`,
			`invalid account settings: account \"primary\": runner claude-code's default_account cannot be turned off`},
		"bad date": {`{"auto_merge":true,"accounts":{"secondary":{"enabled_until":"soon"}}}`,
			`invalid account settings: account \"secondary\": enabled_until \"soon\": want a date, 2006-01-02`},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeSettings{}
			check(t, send(accountsAPI(f), http.MethodPut, globalSettingsPath, testOwner, tc.body), http.StatusBadRequest,
				`{"error":"`+tc.want+`"}`+"\n")
			if len(f.globalUpdated) != 0 {
				t.Fatalf("a refused edit was stored: %+v", f.globalUpdated)
			}
		})
	}
}
