package dispatch_test

import (
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// Choice names of choicesFixture: the row's choices, and choices a
// task's labels name, which select nothing.
const (
	rowCores    = "cores:6"
	rowMemory   = "memory:16"
	labelCores  = "cores:2"
	labelMemory = "memory:2"
)

// choicesFixture is the fixture with cores and memory choices.
func choicesFixture(t *testing.T) dispatch.Config {
	t.Helper()
	cfg := fixture(t)
	cfg.CoreChoices = map[string]int{rowCores: 6, labelCores: 2}
	cfg.MemoryChoices = map[string]string{rowMemory: "16Gi", labelMemory: "2Gi"}
	return cfg
}

// withRow is s with its task row choosing r.
func withRow(s sample, r route.Resources) sample {
	s.state.TaskResources = &r
	return s
}

// withLinkedRow is the pull request sample s whose linked task carries
// labels and whose row chooses r.
func withLinkedRow(s sample, r route.Resources, labels ...string) sample {
	linked := *linkedTask(labels...)
	linked.Resources = r
	s.state.PRTask = &linked
	return s
}

// TestRowChoicesMatchGoldens: a task row's choice sets the run's CPU
// request and memory limit, whatever the task's labels: the Task built
// with labels naming other choices is the same golden.
func TestRowChoicesMatchGoldens(t *testing.T) {
	cfg := choicesFixture(t)
	row := route.Resources{Cores: rowCores, Memory: rowMemory}
	cases := []struct {
		name, golden string
		sample       sample
		family       run.Family
		mode         profile.Mode
	}{
		{"row", "implement-row-resources", withRow(taskUpdated(blockedTask(gordonID), "claude-opus"), row),
			run.TaskImplement, profile.ModeImplement},
		{"row over labels", "implement-row-resources",
			withRow(taskUpdated(blockedTask(gordonID, labelCores, labelMemory), "claude-opus"), row),
			run.TaskImplement, profile.ModeImplement},
		{"linked row", "pr-followup-row-resources", withLinkedRow(prComment(), row),
			run.PRFollowUp, profile.ModeFollowUp},
		{"linked row over labels", "pr-followup-row-resources", withLinkedRow(prComment(), row, labelCores, labelMemory),
			run.PRFollowUp, profile.ModeFollowUp},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { matchBuiltGolden(t, cfg, tc.golden, tc.sample, tc.family, tc.mode) })
	}
}

// TestLabelsSelectNoChoice: labels naming configured choices select
// nothing: a row with no choice, an unread row (nil) or one choosing only
// cores leave the rest to the composed pod (no default is configured).
func TestLabelsSelectNoChoice(t *testing.T) {
	cfg := choicesFixture(t)
	labelled := taskUpdated(blockedTask(gordonID, labelCores, labelMemory), "claude-opus")
	cases := []struct {
		name                      string
		sample                    sample
		cpu, memRequest, memLimit string
	}{
		{"unread row", labelled, "3", "4Gi", "8Gi"},
		{"row without choice", withRow(labelled, route.Resources{}), "3", "4Gi", "8Gi"},
		{"row choosing cores", withRow(labelled, route.Resources{Cores: rowCores}), "6", "4Gi", "8Gi"},
		{"row choosing memory", withRow(labelled, route.Resources{Memory: rowMemory}), "3", "4Gi", "16Gi"},
		{"linked row without choice", withLinkedRow(prComment(), route.Resources{}, labelCores, labelMemory), "3", "4Gi", "8Gi"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			family := run.TaskImplement
			if tc.sample.state.PRTask != nil {
				family = run.PRFollowUp
			}
			rn, _ := prepared(t, cfg, tc.sample, family)
			assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, tc.cpu, tc.memRequest, tc.memLimit)
		})
	}
}

// TestConflictingLabelsRefuseNothing: labels naming different cores and
// memory choices, which used to refuse the Task, are ignored.
func TestConflictingLabelsRefuseNothing(t *testing.T) {
	cfg := choicesFixture(t)
	s := taskUpdated(blockedTask(gordonID, labelCores, rowCores, labelMemory, rowMemory), "claude-opus")
	rn, _ := prepared(t, cfg, s, run.TaskImplement)
	assertResources(t, rn.Task.Spec.Worker.PodOverrides.Resources, "3", "4Gi", "8Gi")
}

// TestRowChoiceNotConfiguredRefusesTask: a row naming a choice the
// configuration no longer lists refuses the Task with its own code,
// rather than falling back on the configured default.
func TestRowChoiceNotConfiguredRefusesTask(t *testing.T) {
	cfg := choicesFixture(t)
	cfg.DefaultCores = rowCores
	cfg.DefaultMemory = rowMemory
	labelled := taskUpdated(blockedTask(gordonID, labelCores, labelMemory), "claude-opus")
	cases := []struct {
		name string
		row  route.Resources
		code string
	}{
		{"cores", route.Resources{Cores: "cores:64"}, dispatch.CodeUnknownCoreChoice},
		{"memory", route.Resources{Memory: "memory:1Ti"}, dispatch.CodeUnknownMemoryChoice},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fd := preparedCoreDecision(t, cfg, withRow(labelled, tc.row))
			if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+tc.code || len(fd.Runs) != 0 {
				t.Fatalf("decision = %s %s, %d runs; want reject %s", fd.Outcome, fd.Reason, len(fd.Runs), tc.code)
			}
		})
	}
	t.Run("linked cores", func(t *testing.T) {
		fd := decided(t, dispatch.Builder{Routing: profiletest.Defaults(), Config: cfg},
			withLinkedRow(prComment(), route.Resources{Cores: "cores:64"}, labelCores), run.PRFollowUp)
		if fd.Outcome != route.Reject || fd.Reason != dispatch.ReasonPrefix+dispatch.CodeUnknownCoreChoice {
			t.Fatalf("decision = %s %s; want reject %s", fd.Outcome, fd.Reason, dispatch.CodeUnknownCoreChoice)
		}
	})
}
