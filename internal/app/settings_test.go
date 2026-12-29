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
	// global is the global settings' read, globalErr its failure.
	global    store.GlobalSettings
	globalErr error
}

func (f *fakeSeeder) GlobalSettings(context.Context) (store.GlobalSettings, error) {
	return f.global, f.globalErr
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

// TestSeedProjectSettingsTakesTheGlobalAgent: a new project's row takes
// the global implementation agent, and a database without the global
// settings' row seeds as before.
func TestSeedProjectSettingsTakesTheGlobalAgent(t *testing.T) {
	cfg := seedConfig(nil)
	cfg.Routing.Variants = map[string]profile.Variant{"claude-opus": {}, "gpt-sol": {}}
	for name, c := range map[string]struct {
		f    *fakeSeeder
		want string
	}{
		"global agent": {&fakeSeeder{global: store.GlobalSettings{Agents: &store.AgentDefaults{
			Implementation: "gpt-sol"}}}, "gpt-sol"},
		"none set":  {&fakeSeeder{global: store.GlobalSettings{Agents: &store.AgentDefaults{}}}, "claude-opus"},
		"no row":    {&fakeSeeder{globalErr: store.ErrNoGlobalSettings}, "claude-opus"},
		"no agents": {&fakeSeeder{}, "claude-opus"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := seedProjectSettings(context.Background(), cfg, c.f, discardLog()); err != nil {
				t.Fatal(err)
			}
			if len(c.f.seeds) != 1 || c.f.seeds[0].DefaultAgent != c.want {
				t.Fatalf("seeds %+v, want agent %s", c.f.seeds, c.want)
			}
		})
	}
	down := errors.New("down")
	f := &fakeSeeder{globalErr: down}
	err := seedProjectSettings(context.Background(), cfg, f, discardLog())
	if !errors.Is(err, down) || err.Error() != "reading the global settings: down" || f.seeds != nil {
		t.Fatalf("seedProjectSettings = %v, seeds %+v, want the wrapped read error and no seed", err, f.seeds)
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

// fakeMover records the labels a move is given.
type fakeMover struct {
	modes []store.LegacyOpsLabel
	err   error
}

func (f *fakeMover) MoveLabelledOpsTasks(_ context.Context, modes []store.LegacyOpsLabel) (int, error) {
	f.modes = modes
	return len(modes), f.err
}

// TestMoveLabelledOpsTasksReadsTheRetiredKeys: the worker's start moves
// the tasks of each retired label mode to its target, with the label,
// owner and projects the configuration still holds, and fails on the
// store's error.
func TestMoveLabelledOpsTasksReadsTheRetiredKeys(t *testing.T) {
	cfg := seedConfig(nil)
	p := &cfg.Routing.Policy
	p.OpsLabel, p.OpsOwner, p.OpsProjects = "ops", "eric", []string{"hollingsworth"}
	p.AnsibleApplyLabel, p.AnsibleApplyOwner = "ansible-apply", "eric"
	f := &fakeMover{}
	if err := moveLabelledOpsTasks(context.Background(), cfg, f, discardLog()); err != nil {
		t.Fatal(err)
	}
	want := []store.LegacyOpsLabel{
		{Label: "ops", Owner: "eric", Target: "cluster", Projects: []string{"hollingsworth"}},
		{Target: "aws"},
		{Label: "ansible-apply", Owner: "eric", Target: "ansible"},
	}
	if !reflect.DeepEqual(f.modes, want) {
		t.Fatalf("moved %+v, want %+v", f.modes, want)
	}
	down := errors.New("down")
	if err := moveLabelledOpsTasks(context.Background(), cfg, &fakeMover{err: down}, discardLog()); !errors.Is(err, down) {
		t.Fatalf("moveLabelledOpsTasks = %v, want the store error", err)
	}
}

// fakeRetirer counts the retirements asked of it.
type fakeRetirer struct {
	calls int
	err   error
}

func (f *fakeRetirer) RetireDiscussRows(context.Context) (int, error) {
	f.calls++
	return 1, f.err
}

// TestRetireDiscussRowsAtStart: the worker's start retires the discuss
// rows once and fails on the store's error.
func TestRetireDiscussRowsAtStart(t *testing.T) {
	f := &fakeRetirer{}
	if err := retireDiscussRows(context.Background(), f, discardLog()); err != nil || f.calls != 1 {
		t.Fatalf("retireDiscussRows = %v after %d calls, want one call", err, f.calls)
	}
	down := errors.New("down")
	if err := retireDiscussRows(context.Background(), &fakeRetirer{err: down}, discardLog()); !errors.Is(err, down) {
		t.Fatalf("retireDiscussRows = %v, want the store error", err)
	}
}
