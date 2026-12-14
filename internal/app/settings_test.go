package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/apiv2"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

type fakeSeeder struct {
	seeds []store.ProjectSettings
	err   error
}

func (f *fakeSeeder) SeedProjectSettings(_ context.Context, seeds []store.ProjectSettings) (int, error) {
	f.seeds = seeds
	return len(seeds), f.err
}

func seedConfig(k *config.Kelos) config.Worker {
	return config.Worker{Kelos: k, Routing: profile.Config{DefaultVariant: "claude-opus",
		Projects: []profile.Project{{Name: "gordon"}}}}
}

func TestSeedProjectSettingsUsesTheDispatchLimits(t *testing.T) {
	f := &fakeSeeder{}
	k := &config.Kelos{Dispatch: dispatch.Config{Limits: dispatch.Limits{Variants: map[string]int{"claude-opus": 5}}}}
	if err := seedProjectSettings(context.Background(), seedConfig(k), f, discardLog()); err != nil {
		t.Fatal(err)
	}
	want := []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-opus", DefaultMode: store.ModeAsk,
		Reviewers: []string{}, ConcurrencySlots: 5, FixSuggestions: true}}
	if !reflect.DeepEqual(f.seeds, want) {
		t.Fatalf("seeds %+v, want %+v", f.seeds, want)
	}
}

func TestSeedProjectSettingsWithoutDispatchIsUnbounded(t *testing.T) {
	f := &fakeSeeder{}
	if err := seedProjectSettings(context.Background(), seedConfig(nil), f, discardLog()); err != nil {
		t.Fatal(err)
	}
	if len(f.seeds) != 1 || f.seeds[0].ConcurrencySlots != 0 {
		t.Fatalf("seeds %+v, want one unbounded project", f.seeds)
	}
}

func TestSeedProjectSettingsFailure(t *testing.T) {
	down := errors.New("down")
	err := seedProjectSettings(context.Background(), seedConfig(nil), &fakeSeeder{err: down}, discardLog())
	if !errors.Is(err, down) || err.Error() != "seeding project settings: down" {
		t.Fatalf("seedProjectSettings = %v, want the wrapped store error", err)
	}
}

func TestV2APISettingsRoutes(t *testing.T) {
	routes := []struct{ method, path string }{{http.MethodGet, "/v2/projects/gordon/settings"},
		{http.MethodGet, "/v2/tasks/1/transcript"}, {http.MethodGet, "/v2/tasks/1"}, {http.MethodPost, "/v2/tasks/1/commands"}}
	for _, rt := range routes {
		path := rt.path
		get := func(cfg config.Receiver, user string) int {
			req := httptest.NewRequest(rt.method, path, nil)
			if user != "" {
				req.Header.Set(apiv2.HeaderUsername, user)
			}
			rec := httptest.NewRecorder()
			v2API(cfg, nil).Handler().ServeHTTP(rec, req)
			return rec.Code
		}
		if got := get(config.Receiver{}, "eric"); got != http.StatusServiceUnavailable {
			t.Fatalf("%s without an owner = %d, want 503", path, got)
		}
		on := config.Receiver{V2Owner: "eric"}
		if got := get(on, ""); got != http.StatusUnauthorized {
			t.Fatalf("%s without an identity = %d, want 401", path, got)
		}
		if got := get(on, "mallory"); got != http.StatusForbidden {
			t.Fatalf("%s as another user = %d, want 403", path, got)
		}
	}
}

// TestV2APIOwnerRoutesAreWired sends the owner a store-free bad request on
// each route: 400 proves v2API configured it (an unwired route answers 503).
func TestV2APIOwnerRoutesAreWired(t *testing.T) {
	routes := []struct{ method, path, body string }{
		{http.MethodPut, "/v2/projects/gordon/settings", "{}"},
		{http.MethodGet, "/v2/tasks/0/transcript", ""},
		{http.MethodGet, "/v2/tasks/0", ""},
		{http.MethodPost, "/v2/tasks/0/commands", "{}"},
	}
	api := v2API(config.Receiver{V2Owner: "eric"}, nil).Handler()
	for _, rt := range routes {
		req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
		req.Header.Set(apiv2.HeaderUsername, "eric")
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s %s as the owner = %d %s, want 400", rt.method, rt.path, rec.Code, rec.Body)
		}
	}
}

func TestV2APIChatFollowsGlobalSession(t *testing.T) {
	for _, tc := range []struct {
		name    string
		global  *profile.GlobalSession
		status  int
		message string
	}{
		{"off", nil, http.StatusServiceUnavailable, "global chat is not configured"},
		{"on", &profile.GlobalSession{AskSession: profile.AskSession{Name: "global", Variant: "claude-opus"}}, http.StatusBadRequest,
			"after must be non-negative and limit must be from 1 to 200"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Receiver{V2Owner: "eric", Routing: profile.Config{GlobalSession: tc.global}}
			req := httptest.NewRequest(http.MethodGet, "/v2/chat?limit=0", nil)
			req.Header.Set(apiv2.HeaderUsername, "eric")
			rec := httptest.NewRecorder()
			v2API(cfg, nil).Handler().ServeHTTP(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), `"error":"`+tc.message+`"`) {
				t.Fatalf("chat = %d %s, want %d %q", rec.Code, rec.Body, tc.status, tc.message)
			}
		})
	}
}
