package dispatch_test

import (
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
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
	plain := taskUpdated(blockedTask(gordonID), "claude-opus")
	labelled := taskUpdated(blockedTask(gordonID, labelCores, labelMemory), "claude-opus")
	eightLabel := taskUpdated(blockedTask(gordonID, eightCores), "claude-opus")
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

// TestSettingsDefaultsBeforeTheFile: a task's run takes its project
// settings' cores and memory defaults (route.Resources.DefaultCores,
// DefaultMemory), else the global settings' (GlobalDefaultCores,
// GlobalDefaultMemory), before default_cores and default_memory, and its
// row's choice before all; a settings default core_choices or
// memory_choices no longer lists is skipped for the next level, and
// without the file's the composed pod's resources stay. A pull request's
// run takes its linked task's.
func TestSettingsDefaultsBeforeTheFile(t *testing.T) {
	cfg := choicesFixture(t)
	cfg.CoreChoices[defaultCores] = 4
	cfg.MemoryChoices[defaultMemory] = "12Gi"
	cfg.CoreChoices[eightCores] = 8
	cfg.DefaultCores, cfg.DefaultMemory = defaultCores, defaultMemory
	noFile := cfg
	noFile.DefaultCores, noFile.DefaultMemory = "", ""
	plain := taskUpdated(blockedTask(gordonID), "claude-opus")
	settings := route.Resources{DefaultCores: eightCores, DefaultMemory: rowMemory}
	unlisted := route.Resources{DefaultCores: "cores:99", DefaultMemory: "memory:99",
		GlobalDefaultCores: "cores:98", GlobalDefaultMemory: "memory:98"}
	global := route.Resources{GlobalDefaultCores: eightCores, GlobalDefaultMemory: rowMemory}
	projectOverGlobal := route.Resources{DefaultCores: eightCores, GlobalDefaultCores: defaultCores,
		GlobalDefaultMemory: rowMemory}
	projectMemoryOverGlobal := route.Resources{DefaultMemory: labelMemory, GlobalDefaultCores: eightCores,
		GlobalDefaultMemory: rowMemory}
	unlistedProject := route.Resources{DefaultCores: "cores:99", DefaultMemory: "memory:99",
		GlobalDefaultCores: eightCores, GlobalDefaultMemory: rowMemory}
	cases := []struct {
		name                      string
		cfg                       dispatch.Config
		sample                    sample
		family                    run.Family
		cpu, memRequest, memLimit string
	}{
		{"settings defaults", cfg, withRow(plain, settings), run.TaskImplement, "8", "4Gi", "16Gi"},
		{"settings cores only", cfg, withRow(plain, route.Resources{DefaultCores: eightCores}), run.TaskImplement, "8", "4Gi", "12Gi"},
		{"row choice first", cfg, withRow(plain, route.Resources{Cores: rowCores, Memory: labelMemory,
			DefaultCores: eightCores, DefaultMemory: rowMemory}), run.TaskImplement, "6", "2Gi", "2Gi"},
		{"global defaults", cfg, withRow(plain, global), run.TaskImplement, "8", "4Gi", "16Gi"},
		{"project's over the global", cfg, withRow(plain, projectOverGlobal), run.TaskImplement, "8", "4Gi", "16Gi"},
		{"project's memory over the global", cfg, withRow(plain, projectMemoryOverGlobal), run.TaskImplement,
			"8", "2Gi", "2Gi"},
		{"unlisted project's skipped for the global", cfg, withRow(plain, unlistedProject), run.TaskImplement,
			"8", "4Gi", "16Gi"},
		{"unlisted skipped for the file's", cfg, withRow(plain, unlisted), run.TaskImplement, "4", "4Gi", "12Gi"},
		{"settings without the file's", noFile, withRow(plain, settings), run.TaskImplement, "8", "4Gi", "16Gi"},
		{"unlisted without the file's", noFile, withRow(plain, unlisted), run.TaskImplement, "3", "4Gi", "8Gi"},
		{"linked task's settings", cfg, withLinkedRow(prComment(), settings), run.PRFollowUp, "8", "4Gi", "16Gi"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rn, _ := prepared(t, tc.cfg, tc.sample, tc.family)
			assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, tc.cpu, tc.memRequest, tc.memLimit)
		})
	}
}
