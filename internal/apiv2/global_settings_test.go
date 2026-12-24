package apiv2

import (
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

const globalSettingsPath = "/v2/settings"

func TestGlobalSettingsGet(t *testing.T) {
	f := &fakeSettings{global: store.GlobalSettings{AutoMerge: true, UpdatedAt: testUpdated}}
	check(t, send(settingsAPI(t, f).Handler(), http.MethodGet, globalSettingsPath, testOwner, ""), http.StatusOK,
		`{"auto_merge":true,"default_cores":"","default_memory":"","updated_at":"2026-12-06T10:00:00Z","updated_by":""}`+"\n")
}

// TestGlobalSettingsGetStoredDefaults: the answer carries the stored
// cores and memory defaults, each under its own field.
func TestGlobalSettingsGetStoredDefaults(t *testing.T) {
	f := &fakeSettings{global: store.GlobalSettings{AutoMerge: true, UpdatedAt: testUpdated,
		Resources: &store.ResourceDefaults{Cores: "cores:8", Memory: "memory:16"}}}
	check(t, send(settingsAPI(t, f).Handler(), http.MethodGet, globalSettingsPath, testOwner, ""), http.StatusOK,
		`{"auto_merge":true,"default_cores":"cores:8","default_memory":"memory:16","updated_at":"2026-12-06T10:00:00Z",`+
			`"updated_by":""}`+"\n")
}

func TestGlobalSettingsPut(t *testing.T) {
	f := &fakeSettings{global: store.GlobalSettings{AutoMerge: true}}
	h := settingsAPI(t, f).Handler()
	check(t, send(h, http.MethodPut, globalSettingsPath, testOwner, `{"auto_merge":false}`), http.StatusOK,
		`{"auto_merge":false,"default_cores":"","default_memory":"","updated_at":"2026-12-06T10:00:00Z","updated_by":"eric"}`+"\n")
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
