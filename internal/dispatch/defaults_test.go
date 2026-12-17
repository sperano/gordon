package dispatch_test

import (
	"testing"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// Choice names of defaultsFixture's defaults.
const (
	defaultCores  = "cores:4"
	defaultMemory = "memory:12"
	// eightCores is a configured choice a task's label names.
	eightCores = "cores:8"
)

// TestDefaultChoicesApplyLast: a task's run takes default_cores and
// default_memory where its row chooses none, whatever its labels (a
// cores:8 label naming a configured choice included); a pull request
// linked to no task keeps the composed pod's resources.
func TestDefaultChoicesApplyLast(t *testing.T) {
	cfg := choicesFixture(t)
	cfg.CoreChoices[defaultCores] = 4
	cfg.MemoryChoices[defaultMemory] = "12Gi"
	cfg.CoreChoices[eightCores] = 8
	cfg.DefaultCores, cfg.DefaultMemory = defaultCores, defaultMemory
	plain := taskUpdated(vikunjaTask(gordonID), "claude-opus")
	labelled := taskUpdated(vikunjaTask(gordonID, labelCores, labelMemory), "claude-opus")
	eightLabel := taskUpdated(vikunjaTask(gordonID, eightCores), "claude-opus")
	cases := []struct {
		name                      string
		sample                    sample
		family                    run.Family
		cpu, memRequest, memLimit string
	}{
		{"no row, no label", plain, run.TaskImplement, "4", "4Gi", "12Gi"},
		{"row without choice", withRow(plain, route.Resources{}), run.TaskImplement, "4", "4Gi", "12Gi"},
		{"row choosing cores", withRow(plain, route.Resources{Cores: rowCores}), run.TaskImplement, "6", "4Gi", "12Gi"},
		{"row choosing memory", withRow(plain, route.Resources{Memory: rowMemory}), run.TaskImplement, "4", "4Gi", "16Gi"},
		{"labels", labelled, run.TaskImplement, "4", "4Gi", "12Gi"},
		{"cores:8 label", eightLabel, run.TaskImplement, "4", "4Gi", "12Gi"},
		{"cores:8 label, row without choice", withRow(eightLabel, route.Resources{}), run.TaskImplement, "4", "4Gi", "12Gi"},
		{"linked task with a cores:8 label", withLinkedRow(prComment(), route.Resources{}, eightCores), run.PRFollowUp, "4", "4Gi", "12Gi"},
		{"linked task without choice", withLinkedRow(prComment(), route.Resources{}), run.PRFollowUp, "4", "4Gi", "12Gi"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rn, _ := prepared(t, cfg, tc.sample, tc.family)
			assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, tc.cpu, tc.memRequest, tc.memLimit)
		})
	}
	t.Run("pull request linked to no task", func(t *testing.T) {
		s := prComment()
		pr := *s.state.PullRequest
		pr.HeadRef = "fix-typo"
		s.state.PullRequest, s.state.PRTask = &pr, &route.PRTask{DefaultAgent: "claude-opus"}
		rn, _ := prepared(t, cfg, s, run.PRFollowUp)
		assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, "3", "4Gi", "8Gi")
	})
}
