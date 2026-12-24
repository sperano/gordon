package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/ghlife"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/tasklabel"
	"github.com/sperano/gordon/internal/upstream"
	"github.com/sperano/gordon/internal/worker"
)

func TestReadinessKindsAreRouted(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), GitHubAPIURL: "https://api.example"}
	cfg.Readiness = config.Readiness{NtfyURL: "https://ntfy.example", NtfyTopic: "t", NtfyToken: "n"}
	app, err := githubapp.Load(appDir(t), cfg.GitHubAPIURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[action.Kind]worker.Executor{}
	lifecycleExecutors(out, cfg, nil, nil, app, nil)
	if got := providers(t, out[action.Notify]); !slices.Equal(got, []string{upstream.ProviderTask}) {
		t.Errorf("notify writes to %v", got)
	}
	if got := providers(t, out[action.MergePullRequest]); !slices.Equal(got, []string{upstream.ProviderGitHub}) {
		t.Errorf("merge writes to %v", got)
	}
	if got := providers(t, out[action.MergeNow]); !slices.Equal(got, []string{upstream.ProviderGitHub}) {
		t.Errorf("the owner's merge writes to %v", got)
	}
	gh := out[action.MergePullRequest].(worker.ByProvider).Executors[upstream.ProviderGitHub].(*ghlife.Executor)
	if _, ok := gh.Tasks.(*lifecycle.Executor); !ok {
		t.Errorf("a refused merge reports through %T, want the task lifecycle executor", gh.Tasks)
	}
	vk := out[action.Notify].(worker.ByProvider).Executors[upstream.ProviderTask].(*lifecycle.Executor)
	if vk.Ntfy == nil || vk.Ntfy.URL != "https://ntfy.example" || vk.Ntfy.Topic != "t" || vk.Ntfy.Token != "n" {
		t.Errorf("ntfy %+v", vk.Ntfy)
	}
	if n := ntfy(config.Worker{}); n != nil {
		t.Errorf("ntfy %+v without a token", n)
	}
}

func TestReadinessReadersAndReconciler(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), GitHubAPIURL: "https://api.example"}
	sends := &store.Store{}
	rd := readinessReaders(cfg, nil, nil, sends, upstream.GitHub{}, sends)
	if rd.GitHub != nil || rd.Kelos != nil || rd.Ntfy != worker.NtfyReader(sends) || rd.Open == nil ||
		rd.Checks != worker.CheckRecorder(sends) {
		t.Errorf("readers without App and Kelos %+v", rd)
	}
	app, err := githubapp.Load(appDir(t), cfg.GitHubAPIURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: "a", Labels: map[string]string{tasklabel.Name(tasklabel.Task): "5", tasklabel.Name(tasklabel.Role): "pr-open"},
		Annotations: map[string]string{tasklabel.Name(tasklabel.PR): "4"}}, Status: &kelos.Status{Phase: kelos.PhaseRunning}})
	srv.Put(kelos.Task{Metadata: kelos.Metadata{Name: "b", Labels: map[string]string{tasklabel.Name(tasklabel.Task): "6"}}})
	k := &kelos.Client{BaseURL: srv.URL, Namespace: route.KelosNamespace, HTTP: srv.Client()}
	rd = readinessReaders(cfg, k, app, sends, upstream.GitHub{}, sends)
	if _, ok := rd.GitHub.(ghlife.Reads); !ok || rd.Kelos == nil {
		t.Fatalf("readers %+v", rd)
	}
	tasks, err := rd.Kelos.Tasks(context.Background(), tasklabel.Name(tasklabel.Task)+"=5")
	want := []route.KelosTask{{Name: "a", Phase: kelos.PhaseRunning, Labels: map[string]string{tasklabel.Name(tasklabel.Task): "5",
		tasklabel.Name(tasklabel.Role): "pr-open"}, Annotations: map[string]string{tasklabel.Name(tasklabel.PR): "4"}}}
	if err != nil || len(tasks) != 1 || tasks[0].Name != want[0].Name || tasks[0].Phase != want[0].Phase ||
		tasks[0].Labels[tasklabel.Name(tasklabel.Role)] != "pr-open" || tasks[0].Annotations[tasklabel.Name(tasklabel.PR)] != "4" {
		t.Errorf("Tasks = %+v, %v; want %+v", tasks, err, want)
	}
	if r := readinessReconciler(cfg, nil, upstream.GitHub{}, nil, discardLog()); r != nil {
		t.Fatalf("readiness reconciler %+v with no interval", r)
	}
	cfg.Readiness.ReconcileInterval = time.Minute
	if r := readinessReconciler(cfg, nil, upstream.GitHub{}, nil, discardLog()); r == nil || r.Interval != time.Minute ||
		len(r.Config.Projects) == 0 {
		t.Fatalf("readiness reconciler %+v", r)
	}
}
