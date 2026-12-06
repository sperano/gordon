package apiv2

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

const testBuild = "0123456789ab"

type fakeSchema struct {
	pingErr    error
	versions   store.Versions
	versionErr error
	// block, when set, holds every check until it is closed; entered
	// receives one value per check that reached the store.
	block   chan struct{}
	entered chan struct{}
}

func (f *fakeSchema) Ping(context.Context) error {
	if f.block != nil {
		f.entered <- struct{}{}
		<-f.block
	}
	return f.pingErr
}

func (f *fakeSchema) SchemaVersions(context.Context) (store.Versions, error) {
	return f.versions, f.versionErr
}

func do(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHealth(t *testing.T) {
	latest := store.LatestVersions()
	v1Behind, v2Behind, ahead := latest, latest, latest
	v1Behind.V1--
	v2Behind.V2--
	ahead.V1++
	ahead.V2++
	versions := func(v store.Versions) string {
		return fmt.Sprintf(`{"v1":%d,"v2":%d}`, v.V1, v.V2)
	}
	tail := `"api":"v2","build":"` + testBuild + `"`
	req := `"required":` + versions(latest)
	cases := []struct {
		name   string
		schema *fakeSchema
		status int
		body   string
	}{
		{"healthy", &fakeSchema{versions: latest}, http.StatusOK,
			`{"status":"ok",` + tail + `,"schema":` + versions(latest) + `,` + req + `}`},
		{"schema ahead", &fakeSchema{versions: ahead}, http.StatusOK,
			`{"status":"ok",` + tail + `,"schema":` + versions(ahead) + `,` + req + `}`},
		{"database down", &fakeSchema{pingErr: errors.New("refused")}, http.StatusServiceUnavailable,
			`{"status":"unavailable","reason":"database unavailable",` + tail + `,` + req + `}`},
		{"never migrated", &fakeSchema{versionErr: fmt.Errorf("schema v2: %w", store.ErrUnmigrated)}, http.StatusServiceUnavailable,
			`{"status":"unavailable","reason":"schema not migrated",` + tail + `,` + req + `}`},
		{"versions unreadable", &fakeSchema{versionErr: context.DeadlineExceeded}, http.StatusServiceUnavailable,
			`{"status":"unavailable","reason":"database unavailable",` + tail + `,` + req + `}`},
		{"v1 behind", &fakeSchema{versions: v1Behind}, http.StatusServiceUnavailable,
			`{"status":"unavailable","reason":"schema behind",` + tail + `,"schema":` + versions(v1Behind) + `,` + req + `}`},
		{"v2 behind", &fakeSchema{versions: v2Behind}, http.StatusServiceUnavailable,
			`{"status":"unavailable","reason":"schema behind",` + tail + `,"schema":` + versions(v2Behind) + `,` + req + `}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, New(tc.schema, testBuild).Handler(), http.MethodGet, PathHealth)
			if body := strings.TrimSpace(rec.Body.String()); rec.Code != tc.status || body != tc.body {
				t.Fatalf("GET %s = %d %s, want %d %s", PathHealth, rec.Code, body, tc.status, tc.body)
			}
			if ct, cc := rec.Header().Get("Content-Type"), rec.Header().Get("Cache-Control"); ct != "application/json" || cc != "no-store" {
				t.Fatalf("headers Content-Type %q, Cache-Control %q", ct, cc)
			}
		})
	}
}

func TestHealthHead(t *testing.T) {
	rec := do(t, New(&fakeSchema{versions: store.LatestVersions()}, testBuild).Handler(), http.MethodHead, PathHealth)
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD %s = %d, want 200", PathHealth, rec.Code)
	}
}

func TestHealthRefusesOtherMethods(t *testing.T) {
	h := New(&fakeSchema{versions: store.LatestVersions()}, testBuild).Handler()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := do(t, h, method, PathHealth)
		body := strings.TrimSpace(rec.Body.String())
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" ||
			body != `{"error":"method not allowed"}` {
			t.Errorf("%s %s = %d Allow %q %s, want 405", method, PathHealth, rec.Code, rec.Header().Get("Allow"), body)
		}
	}
}

func TestUnknownPathIsNotFound(t *testing.T) {
	h := New(&fakeSchema{}, testBuild).WithOwner(testOwner).Handler()
	for _, path := range []string{Prefix, Prefix + "tasks", PathHealth + "/x"} {
		rec := send(h, http.MethodGet, path, testOwner, "")
		if body := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusNotFound || body != `{"error":"not found"}` {
			t.Errorf("GET %s = %d %s, want 404", path, rec.Code, body)
		}
	}
}

// TestHealthBoundsChecksInFlight: once maxChecks checks hold the store,
// another answers busy without touching it.
func TestHealthBoundsChecksInFlight(t *testing.T) {
	schema := &fakeSchema{versions: store.LatestVersions(), block: make(chan struct{}),
		entered: make(chan struct{}, maxChecks)}
	h := New(schema, testBuild).Handler()
	done := make(chan int, maxChecks)
	for range maxChecks {
		go func() { done <- do(t, h, http.MethodGet, PathHealth).Code }()
	}
	for range maxChecks {
		<-schema.entered
	}
	rec := do(t, h, http.MethodGet, PathHealth)
	if body := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusServiceUnavailable ||
		!strings.HasPrefix(body, `{"status":"unavailable","reason":"busy",`) || strings.Contains(body, `"schema"`) {
		t.Fatalf("GET %s past the bound = %d %s, want 503 busy without schema", PathHealth, rec.Code, body)
	}
	close(schema.block)
	for range maxChecks {
		if code := <-done; code != http.StatusOK {
			t.Fatalf("held check = %d, want 200", code)
		}
	}
	if code := do(t, h, http.MethodGet, PathHealth).Code; code != http.StatusOK {
		t.Fatalf("GET %s after the held checks = %d, want 200: slots released", PathHealth, code)
	}
}
