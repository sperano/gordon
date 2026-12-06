package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
)

type fakeSchema struct {
	pingErr    error
	version    store.Versions
	versionErr error
}

func (f fakeSchema) Ping(context.Context) error { return f.pingErr }
func (f fakeSchema) SchemaVersions(context.Context) (store.Versions, error) {
	return f.version, f.versionErr
}

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	body, _ := io.ReadAll(rec.Body)
	return rec.Code, strings.TrimSpace(string(body))
}

func TestReadiness(t *testing.T) {
	latest := store.LatestVersions()
	v1Ahead, v2Ahead, v1Behind, v2Behind := latest, latest, latest, latest
	v1Ahead.V1++
	v2Ahead.V2++
	v1Behind.V1--
	v2Behind.V2--
	cases := []struct {
		name   string
		schema fakeSchema
		drain  bool
		status int
		body   string
	}{
		{"ready", fakeSchema{version: latest}, false, http.StatusOK, "ready"},
		{"v1 schema ahead", fakeSchema{version: v1Ahead}, false, http.StatusOK, "ready"},
		{"v2 schema ahead", fakeSchema{version: v2Ahead}, false, http.StatusOK, "ready"},
		{"database down", fakeSchema{pingErr: errors.New("refused")}, false, http.StatusServiceUnavailable, "database unavailable"},
		{"never migrated", fakeSchema{versionErr: fmt.Errorf("schema v1: %w", store.ErrUnmigrated)}, false, http.StatusServiceUnavailable, "schema not migrated"},
		{"versions unreadable", fakeSchema{versionErr: context.DeadlineExceeded}, false, http.StatusServiceUnavailable, "database unavailable"},
		{"v1 schema behind", fakeSchema{version: v1Behind}, false, http.StatusServiceUnavailable,
			fmt.Sprintf("schema version %d, want %d", v1Behind.V1, latest.V1)},
		{"v2 schema behind", fakeSchema{version: v2Behind}, false, http.StatusServiceUnavailable,
			fmt.Sprintf("schema v2 version %d, want %d", v2Behind.V2, latest.V2)},
		{"draining", fakeSchema{version: latest}, true, http.StatusServiceUnavailable, "draining"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := &Admin{Store: tc.schema, Metrics: metrics.New()}
			if tc.drain {
				a.Drain()
			}
			for _, prefix := range []string{"", VersionPrefix} {
				status, body := get(t, a.Handler(), prefix+"/readyz")
				if status != tc.status || body != tc.body {
					t.Fatalf("%s/readyz = %d %q, want %d %q", prefix, status, body, tc.status, tc.body)
				}
				if status, body := get(t, a.Handler(), prefix+"/healthz"); status != http.StatusOK || body != "ok" {
					t.Fatalf("%s/healthz = %d %q, want 200 ok whatever readiness says", prefix, status, body)
				}
			}
		})
	}
}

func TestMetricsEndpoint(t *testing.T) {
	m := metrics.New()
	m.Intake.WithLabelValues("vikunja", "accepted", "").Inc()
	m.SetQueues(nil)
	for _, path := range []string{"/metrics", "/v1/metrics"} {
		status, body := get(t, (&Admin{Store: fakeSchema{}, Metrics: m}).Handler(), path)
		if status != http.StatusOK {
			t.Fatalf("%s = %d", path, status)
		}
		for _, want := range []string{
			`gordon_intake_requests_total{reason="",result="accepted",source="vikunja"} 1`,
			`gordon_queue_depth{queue="actions",state="ambiguous"} 0`,
			`gordon_queue_oldest_age_seconds{queue="inbox",state="pending"} 0`,
			"go_goroutines", "process_",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
	}
}

// TestAdminRoutesGETOnly checks the versioned admin routes keep the
// unversioned ones' method restriction and that unknown paths stay 404.
func TestAdminRoutesGETOnly(t *testing.T) {
	h := (&Admin{Store: fakeSchema{version: store.LatestVersions()}, Metrics: metrics.New()}).Handler()
	cases := []struct {
		method, path string
		status       int
	}{
		{http.MethodPost, "/healthz", http.StatusMethodNotAllowed},
		{http.MethodPost, "/v1/healthz", http.StatusMethodNotAllowed},
		{http.MethodPost, "/v1/readyz", http.StatusMethodNotAllowed},
		{http.MethodPost, "/v1/metrics", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/", http.StatusNotFound},
		{http.MethodGet, "/v2/healthz", http.StatusNotFound},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.status {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, rec.Code, tc.status)
		}
	}
}

func TestReadinessWithoutAStore(t *testing.T) {
	notBuilt := errors.New("web app not built")
	cases := []struct {
		name   string
		check  func() error
		drain  bool
		status int
		body   string
	}{
		{"no check", nil, false, http.StatusOK, "ready"},
		{"check passes", func() error { return nil }, false, http.StatusOK, "ready"},
		{"check fails", func() error { return notBuilt }, false, http.StatusServiceUnavailable, "web app not built"},
		{"draining first", func() error { return notBuilt }, true, http.StatusServiceUnavailable, "draining"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := &Admin{Check: c.check, Metrics: metrics.New()}
			if c.drain {
				a.Drain()
			}
			if status, body := get(t, a.Handler(), PathReadyz); status != c.status || body != c.body {
				t.Fatalf("readyz = %d %q, want %d %q", status, body, c.status, c.body)
			}
		})
	}
}

func TestReadinessChecksBeforeTheStore(t *testing.T) {
	a := &Admin{Store: fakeSchema{pingErr: errors.New("refused")}, Check: func() error { return errors.New("not built") },
		Metrics: metrics.New()}
	if status, body := get(t, a.Handler(), PathReadyz); status != http.StatusServiceUnavailable || body != "not built" {
		t.Fatalf("readyz = %d %q, want 503 not built", status, body)
	}
	a.Check = func() error { return nil }
	if status, body := get(t, a.Handler(), PathReadyz); status != http.StatusServiceUnavailable ||
		body != "database unavailable" {
		t.Fatalf("readyz = %d %q, want 503 database unavailable", status, body)
	}
}
