package dispatch_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// memoryRow is a task sample whose row chooses memory choice.
func memoryRow(choice string) sample {
	return withRow(taskUpdated(vikunjaTask(gordonID), "claude-opus"), route.Resources{Memory: choice})
}

// TestRowMemorySetsLimitFromTaskAndLinkedTask: the fresh task's row
// choice sets the memory limit; a run on a pull request takes its linked
// task's row choice, the pull request's own labels selecting nothing.
func TestRowMemorySetsLimitFromTaskAndLinkedTask(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryChoices = map[string]string{"ram:12": "12Gi", "ram:16": "16Gi", "ram:24": "24Gi"}

	taskRun, _ := prepared(t, cfg, memoryRow("ram:16"), run.TaskImplement)
	assertResourcesEqual(t, taskRun.Task.Spec.Worker.PodOverrides.Resources, map[string]map[string]string{
		"requests": {"cpu": "3", "memory": "4Gi"},
		"limits":   {"memory": "16Gi"},
	})

	github := prComment()
	pr := *github.state.PullRequest
	pr.Labels = append(pr.Labels, "ram:12")
	github.state.PullRequest = &pr
	github = withLinkedRow(github, route.Resources{Memory: "ram:24"})
	githubRun, _ := prepared(t, cfg, github, run.PRFollowUp)
	assertResources(t, githubRun.Task.Spec.Worker.PodOverrides.Resources, "3", "4Gi", "24Gi")
}

func TestRowMemoryBelowRequestLowersTheRequest(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryChoices = map[string]string{"ram:2": "2048Mi"}
	rn, _ := prepared(t, cfg, memoryRow("ram:2"), run.TaskImplement)
	assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, "3", "2048Mi", "2048Mi")
}

func TestRowMemoryEqualToRequestKeepsTheRequest(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryChoices = map[string]string{"ram:4": "4096Mi"}
	rn, _ := prepared(t, cfg, memoryRow("ram:4"), run.TaskImplement)
	assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, "3", "4Gi", "4096Mi")
}

func TestRowMemoryAddsMissingLimitsAndKeepsOtherKeys(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryChoices = map[string]string{"ram:16": "16Gi"}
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
			rn, _ := prepared(t, cfg, memoryRow("ram:16"), run.TaskImplement)
			assertResourcesEqual(t, rn.Task.Spec.Worker.PodOverrides.Resources, c.want)
		})
	}
}

func TestRowMemoryOnPodWithoutResources(t *testing.T) {
	cfg := fixture(t)
	cfg.MemoryChoices = map[string]string{"ram:16": "16Gi"}
	f := cfg.Families[run.TaskImplement]
	f.Pod.Resources = nil
	cfg.Families[run.TaskImplement] = f
	setVariantResources(&cfg, nil)
	rn, _ := prepared(t, cfg, memoryRow("ram:16"), run.TaskImplement)
	assertResourcesEqual(t, rn.Task.Spec.Worker.PodOverrides.Resources, map[string]map[string]string{
		"limits": {"memory": "16Gi"},
	})
}

func TestRowCoresAndMemoryCombine(t *testing.T) {
	cfg := fixture(t)
	cfg.CoreChoices = map[string]int{"cores:8": 8}
	cfg.MemoryChoices = map[string]string{"ram:32": "32Gi"}
	s := withRow(taskUpdated(vikunjaTask(gordonID), "claude-opus"), route.Resources{Cores: "cores:8", Memory: "ram:32"})
	rn, _ := prepared(t, cfg, s, run.TaskImplement)
	assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, "8", "4Gi", "32Gi")
}

func TestRowMemoryRefusesMalformedResources(t *testing.T) {
	for name, composed := range map[string]string{
		"limits not an object":        `{"limits":"all"}`,
		"requests not an object":      `{"requests":[1]}`,
		"memory request not a string": `{"requests":{"memory":4}}`,
		"memory request no quantity":  `{"requests":{"memory":"lots"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			cfg := fixture(t)
			cfg.MemoryChoices = map[string]string{"ram:16": "16Gi"}
			f := cfg.Families[run.TaskImplement]
			f.Pod.Resources = nil
			cfg.Families[run.TaskImplement] = f
			setVariantResources(&cfg, json.RawMessage(composed))
			fd := preparedCoreDecision(t, cfg, memoryRow("ram:16"))
			if fd.Outcome != route.Reject || fd.Reason != "task-spec-"+dispatch.CodePod {
				t.Fatalf("decision = %s %s, want pod rejection", fd.Outcome, fd.Reason)
			}
		})
	}
}
