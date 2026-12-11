package dispatch_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

func TestMemoryLabelSetsLimitFromFreshTaskAndLinkedTask(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryLabels = map[string]string{"ram:12": "12Gi", "ram:16": "16Gi", "ram:24": "24Gi"}

	vikunja := taskUpdated(vikunjaTask(gordonID, "ram:12"), "claude-opus")
	fresh := *vikunja.state.Task
	fresh.Labels = []string{"ram:16"}
	vikunja.state.Task = &fresh
	vikunjaRun, _ := prepared(t, cfg, vikunja, run.TaskImplement)
	assertResourcesEqual(t, vikunjaRun.Task.Spec.Worker.PodOverrides.Resources, map[string]map[string]string{
		"requests": {"cpu": "3", "memory": "4Gi"},
		"limits":   {"memory": "16Gi"},
	})

	// A run on a pull request takes its linked task's memory; the pull
	// request's own labels select none.
	github := prComment()
	pr := *github.state.PullRequest
	pr.Labels = append(pr.Labels, "ram:12")
	github.state.PullRequest, github.state.PRTask = &pr, linkedTask("ram:24")
	githubRun, _ := prepared(t, cfg, github, run.PRFollowUp)
	assertResources(t, githubRun.Task.Spec.Worker.PodOverrides.Resources, "3", "4Gi", "24Gi")
}

func TestMemoryLabelBelowRequestLowersTheRequest(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryLabels = map[string]string{"ram:2": "2048Mi"}
	s := taskUpdated(vikunjaTask(gordonID, "ram:2"), "claude-opus")
	rn, _ := prepared(t, cfg, s, run.TaskImplement)
	assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, "3", "2048Mi", "2048Mi")
}

func TestMemoryLabelEqualToRequestKeepsTheRequest(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryLabels = map[string]string{"ram:4": "4096Mi"}
	s := taskUpdated(vikunjaTask(gordonID, "ram:4"), "claude-opus")
	rn, _ := prepared(t, cfg, s, run.TaskImplement)
	assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, "3", "4Gi", "4096Mi")
}

func TestMemoryLabelsLeaveDefaultsAndEquivalentLabelsAlone(t *testing.T) {
	plain := fixture(t)
	configured := fixture(t)
	configured.MemoryLabels = map[string]string{"ram:16": "16Gi", "kelos:ram:16": "16384Mi"}

	s := taskUpdated(vikunjaTask(gordonID, "ram:32"), "claude-opus")
	defaultRun, _ := prepared(t, plain, s, run.TaskImplement)
	configuredRun, _ := prepared(t, configured, s, run.TaskImplement)
	if got, want := string(configuredRun.Task.Spec.Worker.PodOverrides.Resources), string(defaultRun.Task.Spec.Worker.PodOverrides.Resources); got != want {
		t.Fatalf("resources without a configured label = %s, want unchanged %s", got, want)
	}

	// Both aliases select the same quantity; the last one read is written.
	s = taskUpdated(vikunjaTask(gordonID, "ram:16", "kelos:ram:16"), "claude-opus")
	equivalentRun, _ := prepared(t, configured, s, run.TaskImplement)
	assertResources(t, equivalentRun.Task.Spec.Worker.PodOverrides.Resources, "3", "4Gi", "16384Mi")
}

func TestMemoryLabelAddsMissingLimitsAndKeepsOtherKeys(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryLabels = map[string]string{"ram:16": "16Gi"}
	cases := map[string]struct {
		composed string
		want     map[string]map[string]string
	}{
		"no limits": {`{"requests":{"cpu":"1","ephemeral-storage":"2Gi"}}`, map[string]map[string]string{
			"requests": {"cpu": "1", "ephemeral-storage": "2Gi"},
			"limits":   {"memory": "16Gi"},
		}},
		"other limits": {`{"requests":{"memory":"1Gi"},"limits":{"cpu":"7","ephemeral-storage":"3Gi"}}`,
			map[string]map[string]string{
				"requests": {"memory": "1Gi"},
				"limits":   {"cpu": "7", "ephemeral-storage": "3Gi", "memory": "16Gi"},
			}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			setVariantResources(&cfg, json.RawMessage(c.composed))
			s := taskUpdated(vikunjaTask(gordonID, "ram:16"), "claude-opus")
			rn, _ := prepared(t, cfg, s, run.TaskImplement)
			assertResourcesEqual(t, rn.Task.Spec.Worker.PodOverrides.Resources, c.want)
		})
	}
}

func TestMemoryLabelOnPodWithoutResources(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryLabels = map[string]string{"ram:16": "16Gi"}
	f := cfg.Families[run.TaskImplement]
	f.Pod.Resources = nil
	cfg.Families[run.TaskImplement] = f
	setVariantResources(&cfg, nil)
	s := taskUpdated(vikunjaTask(gordonID, "ram:16"), "claude-opus")
	rn, _ := prepared(t, cfg, s, run.TaskImplement)
	assertResourcesEqual(t, rn.Task.Spec.Worker.PodOverrides.Resources, map[string]map[string]string{
		"limits": {"memory": "16Gi"},
	})
}

func TestCoreAndMemoryLabelsCombine(t *testing.T) {
	cfg := fixture(t)
	cfg.CoreLabels = map[string]int{"cores:8": 8}
	cfg.MemoryLabels = map[string]string{"ram:32": "32Gi"}
	s := taskUpdated(vikunjaTask(gordonID, "cores:8", "ram:32"), "claude-opus")
	rn, _ := prepared(t, cfg, s, run.TaskImplement)
	assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, "8", "4Gi", "32Gi")
}

func TestConflictingMemoryLabelsRefuseTask(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryLabels = map[string]string{"ram:8": "8Gi", "ram:16": "16Gi"}
	fd := preparedCoreDecision(t, cfg, taskUpdated(vikunjaTask(gordonID, "ram:8", "ram:16"), "claude-opus"))
	if fd.Outcome != route.Reject || fd.Reason != "task-spec-"+dispatch.CodeMemoryLabelConflict || len(fd.Runs) != 0 || len(fd.Actions) != 0 {
		t.Fatalf("decision = %s %s, %d runs, %d actions", fd.Outcome, fd.Reason, len(fd.Runs), len(fd.Actions))
	}
}

func TestMemoryLabelRefusesMalformedResources(t *testing.T) {
	for name, composed := range map[string]string{
		"limits not an object":        `{"limits":"all"}`,
		"requests not an object":      `{"requests":[1]}`,
		"memory request not a string": `{"requests":{"memory":4}}`,
		"memory request no quantity":  `{"requests":{"memory":"lots"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			cfg := fixture(t)
			cfg.MemoryLabels = map[string]string{"ram:16": "16Gi"}
			f := cfg.Families[run.TaskImplement]
			f.Pod.Resources = nil
			cfg.Families[run.TaskImplement] = f
			setVariantResources(&cfg, json.RawMessage(composed))
			fd := preparedCoreDecision(t, cfg, taskUpdated(vikunjaTask(gordonID, "ram:16"), "claude-opus"))
			if fd.Outcome != route.Reject || fd.Reason != "task-spec-"+dispatch.CodePod {
				t.Fatalf("decision = %s %s, want pod rejection", fd.Outcome, fd.Reason)
			}
		})
	}
}
