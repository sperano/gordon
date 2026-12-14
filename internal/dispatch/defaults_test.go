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
)

// TestDefaultChoicesApplyLast: a task's run takes default_cores and
// default_memory only where neither its row nor its labels choose; a
// pull request linked to no task keeps the composed pod's resources.
func TestDefaultChoicesApplyLast(t *testing.T) {
	cfg := choicesFixture(t)
	cfg.CoreLabels[defaultCores] = 4
	cfg.MemoryLabels[defaultMemory] = "12Gi"
	cfg.DefaultCores, cfg.DefaultMemory = defaultCores, defaultMemory
	plain := taskUpdated(vikunjaTask(gordonID), "claude-opus")
	labelled := taskUpdated(vikunjaTask(gordonID, labelCores, labelMemory), "claude-opus")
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
		{"labels", labelled, run.TaskImplement, "2", "2Gi", "2Gi"},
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
