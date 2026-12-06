package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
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
	want := []store.ProjectSettings{{Project: "gordon", DefaultAgent: "claude-opus", DefaultMode: store.ModeDo,
		Reviewers: []string{}, ConcurrencySlots: 5}}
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
