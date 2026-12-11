package app

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// TestVikunjaExecutorTakesThePushTasks: the lifecycle executor performs
// create-push-task with the routing file's rules, finding a rule's tasks
// in the store and creating them there, for the configured projects.
func TestVikunjaExecutorTakesThePushTasks(t *testing.T) {
	cfg := config.Worker{Routing: profile.Defaults(), Lifecycle: config.Lifecycle{WriteTokenFile: "/token"}}
	cfg.Routing.PushTasks = []profile.PushTask{{Name: "agentshared"}}
	cfg.Routing.Projects = []profile.Project{{Name: "gordon", VikunjaID: 12, AutoAssignVariant: "claude-opus"}}
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, nil, nil, nil)
	vk, ok := out[action.CreatePushTask].(worker.ByProvider).Executors[upstream.ProviderVikunja].(*lifecycle.Executor)
	if !ok {
		t.Fatalf("create-push-task executors %+v", out[action.CreatePushTask])
	}
	if len(vk.PushTasks) != 1 || vk.PushTasks[0].Name != "agentshared" || vk.PushRows == nil || vk.Gordon == nil {
		t.Fatalf("executor push tasks %+v, rows %v, Gordon %v", vk.PushTasks, vk.PushRows, vk.Gordon)
	}
	want := []lifecycle.ProjectRef{{Name: "gordon", VikunjaID: 12, AutoAssignVariant: "claude-opus"}}
	if !reflect.DeepEqual(vk.Projects, want) {
		t.Fatalf("executor projects %+v, want %+v", vk.Projects, want)
	}
}

// TestVikunjaExecutorTakesTheMajorTasks: the Vikunja writer performs
// create-major-task with the routing file's rules and the GitHub reader
// passed in.
func TestVikunjaExecutorTakesTheMajorTasks(t *testing.T) {
	cfg := config.Worker{Routing: profile.Defaults(), Lifecycle: config.Lifecycle{WriteTokenFile: "/token"}}
	prs := upstream.GitHub{Client: &upstream.Client{BaseURL: "https://github.example"}}
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, nil, nil, prs)
	vk, ok := out[action.CreateMajorTask].(worker.ByProvider).Executors[upstream.ProviderVikunja].(*lifecycle.Executor)
	if !ok {
		t.Fatalf("create-major-task executors %+v", out[action.CreateMajorTask])
	}
	if !reflect.DeepEqual(vk.MajorTasks, cfg.Routing.MajorTasks) || len(vk.MajorTasks) != 1 {
		t.Fatalf("executor major tasks %+v, want %+v", vk.MajorTasks, cfg.Routing.MajorTasks)
	}
	if vk.MajorRows == nil {
		t.Fatal("executor finds no major task rows")
	}
	if got, ok := vk.PRs.(upstream.GitHub); !ok || got.Client != prs.Client {
		t.Fatalf("executor reader %+v, want the one passed in", vk.PRs)
	}
}
