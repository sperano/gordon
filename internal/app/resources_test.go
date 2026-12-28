package app

import (
	"log/slog"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/taskflag"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// TestRouterTakesTheResourceChoices: the worker's router may set the
// dispatch file's cores and memory choices, by name and sorted; without
// Kelos, none.
func TestRouterTakesTheResourceChoices(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults()}
	p := processor(cfg, &store.Store{}, metrics.New(), slog.New(slog.DiscardHandler), &worker.Limiter{},
		upstream.GitHub{}, nil)
	if got := p.Router.Choices; got.Cores != nil || got.Memory != nil {
		t.Errorf("router choices %+v without Kelos, want none", got)
	}
	cfg.Kelos = &config.Kelos{Dispatch: dispatch.Config{CoreChoices: map[string]int{"cores:8": 8, "cores:2": 2},
		MemoryChoices: map[string]string{"memory:16": "16Gi", "big": "64Gi"},
		DefaultCores:  "cores:2", DefaultMemory: "memory:16"}}
	p = processor(cfg, &store.Store{}, metrics.New(), slog.New(slog.DiscardHandler), &worker.Limiter{},
		upstream.GitHub{}, nil)
	want := route.ResourceChoices{Cores: []string{"cores:2", "cores:8"}, Memory: []string{"big", "memory:16"},
		DefaultCores: "cores:2", DefaultMemory: "memory:16"}
	if got := p.Router.Choices; !reflect.DeepEqual(got, want) {
		t.Errorf("router choices %+v, want %+v", got, want)
	}
}

// TestRouterStartsResolutionsWithTheirTemplate: the worker's router
// starts speculative resolutions only when the dispatch file has their
// Task template.
func TestRouterStartsResolutionsWithTheirTemplate(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), Kelos: &config.Kelos{}}
	p := processor(cfg, &store.Store{}, metrics.New(), slog.New(slog.DiscardHandler), &worker.Limiter{},
		upstream.GitHub{}, nil)
	if p.Router.SiblingResolve {
		t.Error("router starts resolutions without their template")
	}
	cfg.Kelos.Dispatch.Families = dispatch.Families{dispatch.SiblingConflictFamily: {Prompt: "{{.side_branch}}"}}
	p = processor(cfg, &store.Store{}, metrics.New(), slog.New(slog.DiscardHandler), &worker.Limiter{},
		upstream.GitHub{}, nil)
	if !p.Router.SiblingResolve {
		t.Error("router starts no resolution with their template")
	}
}

// TestResourcesSetterIsRegistered: the store performs set-resources,
// on a worker without Kelos too.
func TestResourcesSetterIsRegistered(t *testing.T) {
	s := &store.Store{}
	ex := executors(config.Worker{Routing: profiletest.Defaults()}, s, nil, nil, nil, discardLog(), nil, nil)
	if got, ok := ex[action.SetResources].(taskflag.ResourcesSetter); !ok || got.Store != s {
		t.Errorf("set-resources executor %#v, want the store's ResourcesSetter", ex[action.SetResources])
	}
}

// TestAccountSetterIsRegistered: the store performs set-account, on a
// worker without Kelos too.
func TestAccountSetterIsRegistered(t *testing.T) {
	s := &store.Store{}
	ex := executors(config.Worker{Routing: profiletest.Defaults()}, s, nil, nil, nil, discardLog(), nil, nil)
	if got, ok := ex[action.SetAccount].(taskflag.AccountSetter); !ok || got.Store != s {
		t.Errorf("set-account executor %#v, want the store's AccountSetter", ex[action.SetAccount])
	}
}
