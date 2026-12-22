package dispatch_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestRowCoresOverrideOnlyCPURequest: the fresh task's row choice sets
// only the CPU request; a run on a pull request takes its linked task's
// row choice, the pull request's own labels selecting nothing.
func TestRowCoresOverrideOnlyCPURequest(t *testing.T) {
	cfg := fixture(t)
	cfg.CoreChoices = map[string]int{"cores:2": 2, "cores:8": 8, "kelos:cores:6": 6}

	task := withRow(taskUpdated(blockedTask(gordonID), "claude-opus"), route.Resources{Cores: "cores:8"})
	taskRun, _ := prepared(t, cfg, task, run.TaskImplement)
	assertResources(t, taskRun.Task.Spec.Worker.PodOverrides.Resources, "8", "4Gi", "8Gi")

	github := prComment()
	pr := *github.state.PullRequest
	pr.Labels = append(pr.Labels, "cores:2")
	github.state.PullRequest = &pr
	github = withLinkedRow(github, route.Resources{Cores: "kelos:cores:6"})
	githubRun, _ := prepared(t, cfg, github, run.PRFollowUp)
	assertResources(t, githubRun.Task.Spec.Worker.PodOverrides.Resources, "6", "4Gi", "8Gi")
}

// TestNoCoreChoiceKeepsComposedCPU: without a row choice or a default, a
// run keeps its composed resources: a pull request linked to no task, or
// a task with no choice.
func TestNoCoreChoiceKeepsComposedCPU(t *testing.T) {
	plain := fixture(t)
	cfg := fixture(t)
	cfg.CoreChoices = map[string]int{"cores:2": 2}
	noTask := prComment()
	pr := *noTask.state.PullRequest
	pr.HeadRef = "fix-typo" // linked to no task, so the router waits for none
	noTask.state.PullRequest, noTask.state.PRTask = &pr, &route.PRTask{DefaultAgent: "claude-opus"}
	for name, c := range map[string]struct {
		s      sample
		family run.Family
	}{
		"pull request linked to no task": {noTask, run.PRFollowUp},
		"task without a choice":          {withRow(taskUpdated(blockedTask(gordonID), "claude-opus"), route.Resources{}), run.TaskImplement},
	} {
		t.Run(name, func(t *testing.T) {
			want, _ := prepared(t, plain, c.s, c.family)
			got, _ := prepared(t, cfg, c.s, c.family)
			if g, w := string(got.Task.Spec.Worker.PodOverrides.Resources), string(want.Task.Spec.Worker.PodOverrides.Resources); g != w {
				t.Fatalf("resources %s, want unchanged %s", g, w)
			}
		})
	}
}

func TestRowCoresAddMissingRequests(t *testing.T) {
	cfg := fixture(t)
	cfg.CoreChoices = map[string]int{"cores:4": 4}
	setVariantResources(&cfg, json.RawMessage(`{"limits":{"memory":"8Gi"}}`))

	s := withRow(taskUpdated(blockedTask(gordonID), "claude-opus"), route.Resources{Cores: "cores:4"})
	rn, _ := prepared(t, cfg, s, run.TaskImplement)
	assertResourcesEqual(t, rn.Task.Spec.Worker.PodOverrides.Resources, map[string]map[string]string{
		"requests": {"cpu": "4"},
		"limits":   {"memory": "8Gi"},
	})
}

func TestRowCoresPreserveOtherResourceKeys(t *testing.T) {
	cfg := fixture(t)
	cfg.CoreChoices = map[string]int{"cores:4": 4}
	setVariantResources(&cfg, json.RawMessage(`{
		"requests":{"cpu":"1","memory":"4Gi","ephemeral-storage":"2Gi","example.com/gpu":"1"},
		"limits":{"cpu":"7","memory":"8Gi","ephemeral-storage":"3Gi"}
	}`))

	s := withRow(taskUpdated(blockedTask(gordonID), "claude-opus"), route.Resources{Cores: "cores:4"})
	rn, _ := prepared(t, cfg, s, run.TaskImplement)
	assertResourcesEqual(t, rn.Task.Spec.Worker.PodOverrides.Resources, map[string]map[string]string{
		"requests": {
			"cpu": "4", "memory": "4Gi", "ephemeral-storage": "2Gi", "example.com/gpu": "1",
		},
		"limits": {"cpu": "7", "memory": "8Gi", "ephemeral-storage": "3Gi"},
	})
}

func TestRowCoresRefuseNonObjectRequests(t *testing.T) {
	cfg := fixture(t)
	cfg.CoreChoices = map[string]int{"cores:2": 2}
	f := cfg.Families[run.TaskImplement]
	f.Pod.Resources = json.RawMessage(`{"requests":"all"}`)
	cfg.Families[run.TaskImplement] = f
	fd := preparedCoreDecision(t, cfg, withRow(taskUpdated(blockedTask(gordonID), "claude-opus"), route.Resources{Cores: "cores:2"}))
	if fd.Outcome != route.Reject || fd.Reason != "task-spec-"+dispatch.CodePod {
		t.Fatalf("decision = %s %s, want pod rejection", fd.Outcome, fd.Reason)
	}
}

func preparedCoreDecision(t *testing.T, cfg dispatch.Config, s sample) route.FamilyDecision {
	t.Helper()
	routing := profiletest.Defaults()
	dec := route.Router{Config: routing}.DecideAuthenticated(s.delivery, s.state, ledger{})
	ev, err := event.Parse(s.delivery)
	if err != nil {
		t.Fatal(err)
	}
	dispatch.Preparer{Builder: dispatch.Builder{Routing: routing, Config: cfg}}.
		Prepare(context.Background(), inboxID, ev, s.state, &dec)
	return dec.Families[0]
}

func setVariantResources(cfg *dispatch.Config, resources json.RawMessage) {
	variant := cfg.Variants["claude-opus"]
	variant.Pod.Resources = resources
	cfg.Variants["claude-opus"] = variant
}

func assertResources(t *testing.T, raw json.RawMessage, cpu, memoryRequest, memoryLimit string) {
	t.Helper()
	var got struct {
		Requests map[string]string `json:"requests"`
		Limits   map[string]string `json:"limits"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Requests["cpu"] != cpu || got.Requests["memory"] != memoryRequest || got.Limits["memory"] != memoryLimit {
		t.Fatalf("resources = %s, want cpu %s, memory request %s, memory limit %s", raw, cpu, memoryRequest, memoryLimit)
	}
}

func assertResourcesEqual(t *testing.T, raw json.RawMessage, want map[string]map[string]string) {
	t.Helper()
	var got map[string]map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("resources = %s, want %s", gotJSON, wantJSON)
	}
}
