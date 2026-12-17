package route

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// TestFamilyStatus covers each family's status change in a task.updated
// decision.
func TestFamilyStatus(t *testing.T) {
	target := action.VikunjaTask(5)
	held := func(kind string) []action.Action { return []action.Action{action.Notice(target, kind, "6")} }
	markDone := []action.Action{action.New(action.MarkDone, target, "")}
	notify := []action.Action{action.Notice(target, notice.StepsWaiting, "sha")}
	for _, c := range []struct {
		name string
		fd   FamilyDecision
		want *StatusChange
	}{
		{"start dispatched", FamilyDecision{Family: run.TaskImplement, Outcome: Dispatch},
			&StatusChange{TaskID: 5, Status: StatusRunning}},
		{"start ignored", FamilyDecision{Family: run.TaskImplement, Outcome: Ignore, Reason: ReasonBlocked}, nil},
		{"done cleanup", FamilyDecision{Family: run.VikunjaDoneCleanup, Outcome: Act}, nil},
		{"chain steps", FamilyDecision{Family: run.VikunjaChain, Outcome: Act},
			&StatusChange{TaskID: 5, Status: StatusRunning, From: chainActiveStatuses}},
		{"chain waits for a subtask", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonChainWaiting},
			&StatusChange{TaskID: 5, Status: StatusRunning, From: chainActiveStatuses}},
		{"chain stopped", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Actions: held(notice.ChainStopped)},
			&StatusChange{TaskID: 5, Status: StatusWaitingOnYou, From: chainActiveStatuses}},
		{"chain on a no-agent subtask", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Actions: held(notice.ChainWaiting)},
			&StatusChange{TaskID: 5, Status: StatusWaitingOnYou, From: chainActiveStatuses}},
		{"chain with no agent", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonNoAgentAssignee,
			Actions: held(notice.ChainNoAgent)}, &StatusChange{TaskID: 5, Status: StatusWaitingOnYou, From: chainActiveStatuses}},
		{"chain blocked", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonBlocked},
			&StatusChange{TaskID: 5, Status: StatusQueued, From: chainActiveStatuses}},
		{"chain complete", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonChainComplete,
			Actions: held(notice.ChainDone)}, &StatusChange{TaskID: 5, Status: StatusReview, From: chainActiveStatuses}},
		{"nested chain complete", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonChainComplete,
			Actions: append(held(notice.ChainDone), markDone...)}, nil},
		{"chain not started", FamilyDecision{Family: run.VikunjaChain, Outcome: Ignore, Reason: ReasonChainIdle}, nil},
		{"step dispatched", FamilyDecision{Family: run.PostMergeSteps, Outcome: Dispatch},
			&StatusChange{TaskID: 5, Status: StatusRunning, From: OpenStatuses}},
		{"steps done", FamilyDecision{Family: run.PostMergeSteps, Outcome: Act, Actions: markDone},
			&StatusChange{TaskID: 5, Status: StatusDone, From: OpenStatuses}},
		{"steps wait for the go", FamilyDecision{Family: run.PostMergeSteps, Outcome: Act, Actions: notify},
			&StatusChange{TaskID: 5, Status: StatusWaitingOnYou, From: OpenStatuses}},
		{"step refused", FamilyDecision{Family: run.PostMergeSteps, Outcome: Reject}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := familyStatus(5, c.fd); !reflect.DeepEqual(got, c.want) {
				t.Fatalf("familyStatus = %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestUpdateStatusTakesTheFirstFamily: the first family that moves the
// task decides, with the task's seed.
func TestUpdateStatusTakesTheFirstFamily(t *testing.T) {
	r := Router{Config: profile.Defaults()}
	proj, _ := r.Config.Project(136)
	tk := event.Task{ID: 5, ProjectID: 136, Title: "T"}
	got := r.updateStatus(proj, tk, []FamilyDecision{
		{Family: run.TaskImplement, Outcome: Ignore},
		{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonBlocked},
		{Family: run.PostMergeSteps, Outcome: Dispatch},
	})
	want := &StatusChange{TaskID: 5, Status: StatusQueued, From: chainActiveStatuses,
		Seed: &TaskSeed{Project: proj.Name, Title: "T", Mode: profile.ModeImplement}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("updateStatus = %+v, want %+v", got, want)
	}
	if got := r.updateStatus(proj, tk, []FamilyDecision{{Family: run.TaskImplement, Outcome: Ignore}}); got != nil {
		t.Fatalf("updateStatus of no moving family = %+v, want nil", got)
	}
}

// TestCommandStatusOfRunSteps: the owner's go makes the task running
// from any status (a closed row included: run-steps refuses a task done
// in Vikunja) once its step run is dispatched; a refused go changes
// nothing.
func TestCommandStatusOfRunSteps(t *testing.T) {
	r := Router{Config: profile.Defaults()}
	proj, _ := r.Config.Project(136)
	tk := event.Task{ID: 5, ProjectID: 136, Title: "T"}
	runSteps := event.Command{Name: event.CommandRunSteps}
	steps := FamilyDecision{Family: run.PostMergeSteps, Outcome: Dispatch}
	got := r.commandStatus(runSteps, proj, tk, commanded{fd: FamilyDecision{Outcome: Act}, steps: &steps})
	want := &StatusChange{TaskID: 5, Status: StatusRunning,
		Seed: &TaskSeed{Project: proj.Name, Title: "T", Mode: profile.ModeImplement}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("commandStatus = %+v, want %+v", got, want)
	}
	if got := r.commandStatus(runSteps, proj, tk, commanded{fd: FamilyDecision{Outcome: Ignore}}); got != nil {
		t.Fatalf("commandStatus of a refused go = %+v, want nil", got)
	}
	start := event.Command{Name: event.CommandStart}
	if got := r.commandStatus(start, proj, tk, commanded{fd: FamilyDecision{Outcome: Act}}); got != nil {
		t.Fatalf("commandStatus of a start = %+v, want nil (its move decides)", got)
	}
}
