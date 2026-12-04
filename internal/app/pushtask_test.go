package app

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/logging"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

// TestLabelMissingLogsAndCounts: a label Gordon cannot see is logged at
// error with its rule and counted; without metrics it is still logged.
func TestLabelMissingLogsAndCounts(t *testing.T) {
	var logs bytes.Buffer
	m := metrics.New()
	labelMissing(m, logging.New(&logs, slog.LevelInfo))("agentshared", "auto-merge")
	if got := testutil.ToFloat64(m.PushTaskLabelMissing); got != 1 {
		t.Fatalf("counter %v, want 1", got)
	}
	for _, want := range []string{`"level":"ERROR"`, `"rule":"agentshared"`, `"label":"auto-merge"`,
		"push task not created: label not visible to Gordon's Vikunja user"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("log %s lacks %s", logs.String(), want)
		}
	}
	logs.Reset()
	labelMissing(nil, logging.New(&logs, slog.LevelInfo))("agentshared", "auto-merge")
	if !strings.Contains(logs.String(), `"label":"auto-merge"`) {
		t.Fatalf("log without metrics: %s", logs.String())
	}
}

// TestVikunjaExecutorTakesThePushTasks: the Vikunja writer performs
// create-push-task with the routing file's rules and the alarm.
func TestVikunjaExecutorTakesThePushTasks(t *testing.T) {
	cfg := config.Worker{Routing: profile.Defaults(), Lifecycle: config.Lifecycle{WriteTokenFile: "/token"}}
	cfg.Routing.PushTasks = []profile.PushTask{{Name: "agentshared"}}
	called := false
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, nil, nil, func(string, string) { called = true })
	vk, ok := out[action.CreatePushTask].(worker.ByProvider).Executors[upstream.ProviderVikunja].(*lifecycle.Executor)
	if !ok {
		t.Fatalf("create-push-task executors %+v", out[action.CreatePushTask])
	}
	if len(vk.PushTasks) != 1 || vk.PushTasks[0].Name != "agentshared" || vk.LabelMissing == nil {
		t.Fatalf("executor push tasks %+v", vk.PushTasks)
	}
	vk.LabelMissing("r", "l")
	if !called {
		t.Fatal("the alarm passed in is not the executor's")
	}
}
