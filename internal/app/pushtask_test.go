package app

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// TestTaskExecutorTakesThePushTasks: the lifecycle executor performs
// create-push-task with the routing file's rules, finding a rule's tasks
// in the store and creating them there, for the configured projects.
func TestTaskExecutorTakesThePushTasks(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults()}
	cfg.Routing.PushTasks = []profile.PushTask{{Name: "agentshared"}}
	cfg.Routing.Projects = []profile.Project{{Name: "gordon", ID: 12, AutoAssignVariant: "claude-opus"}}
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, nil, nil)
	ex, ok := out[action.CreatePushTask].(worker.ByProvider).Executors[upstream.ProviderTask].(*lifecycle.Executor)
	if !ok {
		t.Fatalf("create-push-task executors %+v", out[action.CreatePushTask])
	}
	if len(ex.PushTasks) != 1 || ex.PushTasks[0].Name != "agentshared" || ex.PushRows == nil || ex.Gordon == nil {
		t.Fatalf("executor push tasks %+v, rows %v, Gordon %v", ex.PushTasks, ex.PushRows, ex.Gordon)
	}
	want := []lifecycle.ProjectRef{{Name: "gordon", ID: 12, AutoAssignVariant: "claude-opus"}}
	if !reflect.DeepEqual(ex.Projects, want) {
		t.Fatalf("executor projects %+v, want %+v", ex.Projects, want)
	}
}

// TestTaskExecutorTakesTheMajorTasks: the lifecycle executor performs
// create-major-task with the routing file's rules and the GitHub reader
// passed in.
func TestTaskExecutorTakesTheMajorTasks(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults()}
	prs := upstream.GitHub{Client: &upstream.Client{BaseURL: "https://github.example"}}
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, nil, prs)
	ex, ok := out[action.CreateMajorTask].(worker.ByProvider).Executors[upstream.ProviderTask].(*lifecycle.Executor)
	if !ok {
		t.Fatalf("create-major-task executors %+v", out[action.CreateMajorTask])
	}
	if !reflect.DeepEqual(ex.MajorTasks, cfg.Routing.MajorTasks) || len(ex.MajorTasks) != 1 {
		t.Fatalf("executor major tasks %+v, want %+v", ex.MajorTasks, cfg.Routing.MajorTasks)
	}
	if ex.MajorRows == nil {
		t.Fatal("executor finds no major task rows")
	}
	if got, ok := ex.PRs.(upstream.GitHub); !ok || got.Client != prs.Client {
		t.Fatalf("executor reader %+v, want the one passed in", ex.PRs)
	}
}
