package app

import (
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/argocd"
	"github.com/sperano/gordon/internal/asklane"
	"github.com/sperano/gordon/internal/config"
	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/globalsession"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/lifecycle"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/restart"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/sessionrestart"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/submit"
	"github.com/sperano/gordon/internal/transcript"
	"github.com/sperano/gordon/internal/worker"
)

const kelosToken = "kelos-sa-token"

func dispatchFixture(t *testing.T) dispatch.Config {
	t.Helper()
	b, err := os.ReadFile("../dispatch/testdata/hollingsworth.json")
	if err != nil {
		t.Fatal(err)
	}
	var c dispatch.Config
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// TestServiceSubmitsToKelos: a delivery goes from the
// receiver through the worker's decision and outbox to a Task in Kelos,
// and the reconciler follows the Task to its end.
func TestServiceSubmitsToKelos(t *testing.T) {
	srv := kelostest.New(route.KelosNamespace)
	defer srv.Close()
	token := writeFile(t, t.TempDir(), "token", kelosToken+"\n")
	d := dispatchFixture(t)
	svc := startService(t, func(c *config.Worker) {
		c.Kelos = &config.Kelos{Dispatch: d, APIURL: srv.URL, TokenFile: token, BusyDelay: time.Second}
	})
	// An imported task's row: its runs lead with its Gordon id and push
	// kelos/task-<Gordon id>.
	gordon := svc.startTask(t)
	// The start command's implementation run, as the router names it.
	name := run.Identity{Family: run.TaskImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: testTaskKey,
		GordonTaskID: gordon}.Name()
	eventually(t, "the Task", func() bool { _, ok := srv.Task(name); return ok })
	task, _ := srv.Task(name)
	// The prompt quotes the fresh task and its transcript, read from the
	// store (a failed read would say transcript.NoteUnavailable).
	if task.Metadata.Labels[dispatch.ProfileLabel] != "image-build-submitter" ||
		task.Spec.Worker.PodOverrides.ServiceAccountName != "image-build-submitter" ||
		!strings.Contains(task.Spec.Prompt, "in project Hollingsworth: Ship it\n\n<p>now</p>") ||
		!strings.Contains(task.Spec.Prompt, "<transcript>\n"+transcript.NoteNotStarted) {
		t.Fatalf("submitted Task %+v\n%s", task.Metadata, task.Spec.Prompt)
	}
	// The submitted Task's labels, annotations and spec are the decided
	// one's (kelostest.Diff leaves kelos.dev/ labels out): the dispatch
	// tests check that Task against its golden.
	var decided kelos.Task
	storetest.QueryRow(t, svc.ownerURL, `SELECT task FROM runs WHERE name = $1`, []any{name}, &decided)
	if diff, err := kelostest.Diff(decided, srv.Raw(name)); err != nil || len(diff) != 0 {
		t.Fatalf("submitted Task differs from the decided one at %v, %v", diff, err)
	}
	if srv.Authorization() != "Bearer "+kelosToken {
		t.Fatalf("Kelos Authorization %q", srv.Authorization())
	}
	eventually(t, "the active run", func() bool {
		return svc.count(t, `SELECT count(*) FROM runs WHERE state = 'active' AND task_exists`) == 1
	})
	srv.SetPhase(name, kelos.PhaseSucceeded)
	eventually(t, "the finished run", func() bool {
		return svc.count(t, `SELECT count(*) FROM runs WHERE state = 'finished' AND task_exists`) == 1
	})
	// The observation is counted after its write: scrape until it shows.
	// Each sample ends its line: "... 1" must not match "... 10".
	for _, want := range []string{"gordon_kelos_submissions_total{result=\"created\"} 1\n",
		"gordon_kelos_requests_total{op=\"create\",result=\"ok\"} 1\n", "gordon_run_observations_total{state=\"finished\"} 1\n"} {
		eventually(t, want, func() bool {
			_, wm := httpGet(t, "http://"+svc.worker[ServerAdmin]+"/metrics")
			return strings.Contains(wm, want)
		})
	}
	svc.cancel()
	for range 2 {
		if err := <-svc.done; err != nil {
			t.Fatalf("mode exited with %v", err)
		}
	}
	if strings.Contains(svc.logs.String(), kelosToken) {
		t.Fatal("a token reached the log")
	}
}

// TestGlobalSessionWiring: with a global Session, the replace executor
// is registered; with templates, the chats get the lifecycle, refreshing
// through the client.
func TestGlobalSessionWiring(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), Kelos: &config.Kelos{BusyDelay: time.Second}}
	s, k := &store.Store{}, &kelos.Client{}
	if _, ok := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)[action.ReplaceGlobalSession]; ok {
		t.Fatal("a replace executor without a global Session")
	}
	g := &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat", Variant: "claude-opus"}}
	cfg.Routing.GlobalSession = g
	ex := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)
	if r, ok := ex[action.ReplaceGlobalSession].(*globalsession.Executor); !ok || r.Kelos != k || r.Store != s ||
		r.Global.Name != "global-chat" || r.BusyDelay != time.Second || r.Log == nil {
		t.Fatalf("replace executor %+v", ex[action.ReplaceGlobalSession])
	}
	if chat := ex[action.ChatSession].(*asklane.Executor); chat.Global != nil {
		t.Fatalf("an unmanaged Session's chats got a lifecycle %+v", chat.Global)
	}
	g.Templates = []profile.SessionTemplate{{Name: "claude", Variant: "claude-opus"}}
	chat := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)[action.ChatSession].(*asklane.Executor)
	if chat.Global == nil || chat.Global.Store != s || chat.Global.Refresh == nil || !chat.Global.Config.Managed() {
		t.Fatalf("chat lifecycle %+v", chat.Global)
	}
}

// TestRestartSessionWiring: with Kelos, the restart-session executor
// reads through the client, records in the store, and authors its notices
// as Gordon's service user.
func TestRestartSessionWiring(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), Kelos: &config.Kelos{}}
	cfg.Routing.Policy.ServiceUser = "gordon-bot"
	s, k := &store.Store{}, &kelos.Client{}
	ex, ok := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)[action.RestartSession].(*sessionrestart.Executor)
	if !ok || ex.Kelos != k || ex.Store != s || ex.Author != "gordon-bot" || ex.Log == nil {
		t.Fatalf("restart-session executor %+v", ex)
	}
}

// TestSubmitRepositoryWiring: with the GitHub App, the submit executor
// holds runs on the App's view of the routing projects' repositories, its
// hold notices on the store authored by Gordon's service user; without
// it, it checks none.
func TestSubmitRepositoryWiring(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), Kelos: &config.Kelos{}}
	cfg.Routing.Policy.ServiceUser = "gordon-bot"
	s, k := &store.Store{}, &kelos.Client{}
	bare := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)[action.SubmitTask].(*submit.Executor)
	if bare.Repositories != nil || bare.Projects != nil || bare.Notices != nil || bare.Author != "" {
		t.Fatalf("submit executor without the App checks repositories: %+v", bare)
	}
	app := &githubapp.App{}
	ex := executors(cfg, s, k, app, nil, discardLog(), nil, nil)[action.SubmitTask].(*submit.Executor)
	if r, ok := ex.Repositories.(submit.AppRepositories); !ok || r.App != app {
		t.Fatalf("submit repositories %#v, want the App's", ex.Repositories)
	}
	if ex.Notices != s || ex.Author != "gordon-bot" || !reflect.DeepEqual(ex.Projects, cfg.Routing.Projects) {
		t.Fatalf("submit notices %v by %q on projects %v", ex.Notices, ex.Author, ex.Projects)
	}
}

// TestOnDemandWiring: the asks get the on-demand Sessions, creating
// through the client, only when the routing names one.
func TestOnDemandWiring(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), Kelos: &config.Kelos{}}
	s, k := &store.Store{}, &kelos.Client{}
	cfg.Routing.Projects[0].AskSession = &profile.AskSession{Name: "ask-warm", Variant: "claude-opus"}
	if ask := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)[action.AskSession].(*asklane.Executor); ask.OnDemand != nil {
		t.Fatalf("warm Sessions only got on-demand %+v", ask.OnDemand)
	}
	cfg.Routing.Projects[0].AskSession = &profile.AskSession{Name: "ask-cold", Variant: "claude-opus", OnDemand: true}
	ask := executors(cfg, s, k, nil, nil, discardLog(), nil, nil)[action.AskSession].(*asklane.Executor)
	if ask.OnDemand == nil || ask.OnDemand.Kelos != k ||
		!reflect.DeepEqual(ask.OnDemand.Sessions, map[string]bool{"ask-cold": true}) {
		t.Fatalf("on-demand %+v", ask.OnDemand)
	}
}

// TestPasses: the observer (its completion record first, then the
// failure notices, then the step logs; the slot wake-ups when a run
// finishes), the limit restarts, the steps wait, the slot wake-ups'
// backstop, the subtask wakes' backstop, the complete parents' sweep,
// the stale drafts' sweep, the stalled asks' notices and the global
// Session's pass.
func TestPasses(t *testing.T) {
	cfg := config.Worker{Routing: profiletest.Defaults(), Kelos: &config.Kelos{}, Restart: config.Restart{Max: 4, Grace: time.Minute,
		Fallback: time.Hour}, ReconcileInterval: 2 * time.Minute}
	k := &kelos.Client{}
	if got := passes(cfg, nil, nil, nil, nil, nil, discardLog()); got != nil {
		t.Fatalf("passes without Kelos %v", got)
	}
	syncs := &argocd.Syncs{}
	checks := checkReaderStub{}
	m := metrics.New()
	got := passes(cfg, nil, k, syncs, checks, m, discardLog())
	if len(got) != 9 {
		t.Fatalf("passes %v", got)
	}
	if p, ok := got[8].(*globalsession.Pass); !ok || p.Kelos != k || p.Global != cfg.Routing.GlobalSession ||
		p.Namespace != "kelos-agents" || p.Log == nil {
		t.Errorf("global session pass %+v, want the client, the configuration's Session, the namespace and a logger", got[8])
	}
	if w, ok := got[7].(*asklane.StallWatch); !ok || w.Author != cfg.Routing.Policy.ServiceUser ||
		w.Metrics != m || w.Now == nil || w.Log == nil {
		t.Errorf("ask stall watch %+v, want the service user, the metrics, a clock and a logger", got[7])
	}
	if d, ok := got[6].(*lifecycle.DraftSweep); !ok || d.Store == nil || len(d.Projects) == 0 || d.Log == nil {
		t.Errorf("draft sweep %+v, want the store, the projects and a logger", got[6])
	}
	if c, ok := got[5].(*worker.CompleteParentsSweep); !ok || c.Store == nil || len(c.Config.Projects) == 0 || c.Log == nil {
		t.Errorf("complete parents sweep %+v, want the store, the projects and a logger", got[5])
	}
	obs, ok := got[0].(*submit.Observer)
	if !ok || len(obs.Finished) != 5 || len(obs.Ended) != 1 {
		t.Fatalf("observer %+v", got[0])
	}
	if w, ok := got[3].(*worker.SlotWake); !ok || obs.Freed != w || w.Interval != 2*time.Minute || w.Now == nil ||
		len(w.Config.Projects) == 0 {
		t.Errorf("slot wake %+v (observer's %v), want the backstop pass and the observer's hook", got[3], obs.Freed)
	}
	if _, ok := obs.Finished[0].(*submit.Completions); !ok {
		t.Errorf("first hook %T, want the completion record", obs.Finished[0])
	}
	if f, ok := obs.Finished[1].(*lifecycle.Failures); !ok || len(f.Projects) == 0 {
		t.Errorf("second hook %T, want the failure notices with the projects", obs.Finished[1])
	}
	if l, ok := obs.Finished[2].(*submit.StepLogs); !ok || len(l.Projects) == 0 {
		t.Errorf("third hook %T, want the step logs with the projects", obs.Finished[2])
	}
	if h, ok := obs.Finished[3].(*submit.RunStatus); !ok || h.Store == nil {
		t.Errorf("fourth hook %T, want the run status with the store", obs.Finished[3])
	}
	if h, ok := obs.Ended[0].(*submit.ReviewChecks); !ok || h.GitHub != checks || h.Metrics != m ||
		len(h.Projects) == 0 || h.Log == nil {
		t.Errorf("ended hook %+v, want the review checks with the reader, the metrics and the projects", obs.Ended[0])
	}
	r, ok := got[1].(*restart.Reaper)
	if !ok || r.MaxRestarts != 4 || r.Grace != time.Minute || r.Fallback != time.Hour || len(r.Config.Projects) == 0 {
		t.Errorf("limit restarts %+v", got[1])
	}
	if w, ok := got[2].(*worker.StepsWait); !ok || w.Interval != 2*time.Minute || len(w.Config.Projects) == 0 ||
		w.Now == nil || w.Syncs != syncs {
		t.Errorf("steps wait %+v, want the ArgoCD reader", got[2])
	}
	if w := passes(cfg, nil, k, nil, nil, nil, discardLog())[2].(*worker.StepsWait); w.Syncs != nil {
		t.Errorf("steps wait without ArgoCD reads %v", w.Syncs)
	}
}

// checkReaderStub is a check-run reader the wiring passes through.
type checkReaderStub struct{}

func (checkReaderStub) CheckRuns(context.Context, string, string) ([]event.CheckRun, error) {
	return nil, nil
}
