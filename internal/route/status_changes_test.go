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
		// chainStarted is a drag that starts a chain.
		chainStarted bool
	}{
		{"start dispatched", FamilyDecision{Family: run.VikunjaImplement, Outcome: Dispatch},
			&StatusChange{TaskID: 5, Status: StatusRunning}, false},
		{"start ignored", FamilyDecision{Family: run.VikunjaImplement, Outcome: Ignore, Reason: ReasonBlocked}, nil, false},
		{"blocker wait", FamilyDecision{Family: run.VikunjaBlockerWait, Outcome: Act},
			&StatusChange{TaskID: 5, Status: StatusQueued, From: OpenStatuses}, false},
		{"drag-cancel", FamilyDecision{Family: run.VikunjaDragCancel, Outcome: Act},
			&StatusChange{TaskID: 5, Status: StatusBacklog, From: OpenStatuses}, false},
		{"drag with no live run", FamilyDecision{Family: run.VikunjaDragCancel, Outcome: Ignore, Reason: ReasonNoLiveAgent},
			&StatusChange{TaskID: 5, Status: StatusBacklog, From: []string{StatusQueued}}, false},
		{"drag in review", FamilyDecision{Family: run.VikunjaDragCancel, Outcome: Ignore, Reason: ReasonPROpen}, nil, false},
		{"done cleanup", FamilyDecision{Family: run.VikunjaDoneCleanup, Outcome: Act}, nil, false},
		{"chain steps", FamilyDecision{Family: run.VikunjaChain, Outcome: Act},
			&StatusChange{TaskID: 5, Status: StatusRunning, From: chainActiveStatuses}, false},
		{"chain started by a drag", FamilyDecision{Family: run.VikunjaChain, Outcome: Act},
			&StatusChange{TaskID: 5, Status: StatusRunning}, true},
		{"chain waits for a subtask", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonChainWaiting},
			&StatusChange{TaskID: 5, Status: StatusRunning, From: chainActiveStatuses}, false},
		{"chain paused", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonChainPaused},
			&StatusChange{TaskID: 5, Status: StatusBacklog, From: []string{StatusQueued, StatusRunning, StatusWaitingOnYou}}, false},
		{"chain stopped", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Actions: held(notice.ChainStopped)},
			&StatusChange{TaskID: 5, Status: StatusWaitingOnYou, From: chainActiveStatuses}, false},
		{"chain started on a stopped subtask", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Actions: held(notice.ChainStopped)},
			&StatusChange{TaskID: 5, Status: StatusWaitingOnYou}, true},
		{"chain on a no-agent subtask", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Actions: held(notice.ChainWaiting)},
			&StatusChange{TaskID: 5, Status: StatusWaitingOnYou, From: chainActiveStatuses}, false},
		{"chain with no agent", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonNoAgentAssignee,
			Actions: held(notice.ChainNoAgent)}, &StatusChange{TaskID: 5, Status: StatusWaitingOnYou, From: chainActiveStatuses}, false},
		{"chain blocked", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonBlocked},
			&StatusChange{TaskID: 5, Status: StatusQueued, From: chainActiveStatuses}, false},
		{"chain started blocked", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonBlocked},
			&StatusChange{TaskID: 5, Status: StatusQueued}, true},
		{"chain complete", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonChainComplete,
			Actions: held(notice.ChainDone)}, &StatusChange{TaskID: 5, Status: StatusReview, From: chainActiveStatuses}, false},
		{"chain started complete", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonChainComplete,
			Actions: held(notice.ChainDone)}, &StatusChange{TaskID: 5, Status: StatusReview}, true},
		{"nested chain complete", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonChainComplete,
			Actions: append(held(notice.ChainDone), markDone...)}, nil, false},
		{"chain not started", FamilyDecision{Family: run.VikunjaChain, Outcome: Ignore, Reason: ReasonChainIdle}, nil, false},
		{"chain with no subtasks", FamilyDecision{Family: run.VikunjaChain, Outcome: Act, Reason: ReasonChainNoTasks}, nil, true},
		{"step dispatched", FamilyDecision{Family: run.PostMergeSteps, Outcome: Dispatch},
			&StatusChange{TaskID: 5, Status: StatusRunning, From: OpenStatuses}, false},
		{"steps done", FamilyDecision{Family: run.PostMergeSteps, Outcome: Act, Actions: markDone},
			&StatusChange{TaskID: 5, Status: StatusDone, From: OpenStatuses}, false},
		{"steps wait for the go", FamilyDecision{Family: run.PostMergeSteps, Outcome: Act, Actions: notify},
			&StatusChange{TaskID: 5, Status: StatusWaitingOnYou, From: OpenStatuses}, false},
		{"step refused", FamilyDecision{Family: run.PostMergeSteps, Outcome: Reject}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := familyStatus(5, c.fd, c.chainStarted); !reflect.DeepEqual(got, c.want) {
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
		{Family: run.VikunjaImplement, Outcome: Ignore},
		{Family: run.VikunjaBlockerWait, Outcome: Act},
		{Family: run.VikunjaDragCancel, Outcome: Act},
	}, false)
	want := &StatusChange{TaskID: 5, Status: StatusQueued, From: OpenStatuses,
		Seed: &TaskSeed{Project: proj.Name, Title: "T", Mode: profile.ModeImplement}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("updateStatus = %+v, want %+v", got, want)
	}
	if got := r.updateStatus(proj, tk, []FamilyDecision{{Family: run.VikunjaImplement, Outcome: Ignore}}, false); got != nil {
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
