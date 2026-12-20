package route_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// failedInbox is the inbox row of the failed runs these tests restart.
const failedInbox = 41

// restartHead is the pull request head the failed PR runs ran on.
const restartHead = "0123456789abcdef0123456789abcdef01234567"

// failedRun is task 5's latest run of identity id, finished Failed, its
// built Task stored.
func failedRun(id run.Identity) *route.LatestRun {
	return &route.LatestRun{Name: id.Name(), InboxID: failedInbox, Finished: true, Phase: kelos.PhaseFailed,
		Identity: id, Profile: profile.Resolved{ConfigVersion: "v7", Variant: id.Variant, Model: "opus", Effort: "high"},
		Task: &kelos.Task{Metadata: kelos.Metadata{Name: id.Name()}, Spec: kelos.Spec{Prompt: "the same prompt"}}}
}

// implIdentity is task 5's implementation run.
func implIdentity() run.Identity {
	return run.Identity{Family: run.TaskImplement, Project: "sillage", Variant: "claude-opus", TaskID: 5, GordonTaskID: 5}
}

// restartHeadRef is the pull request head branch the failed PR runs
// pushed to.
const restartHeadRef = "kelos/task-5"

// opsIdentity is task 5's implementation run in the ops mode set.
func opsIdentity(set func(*run.Identity)) run.Identity {
	id := implIdentity()
	set(&id)
	return id
}

// restartKinds are a failed run of every kind a restart restarts,
// whether its restart makes the task running, and the branch a pull
// request run's restart must keep ("" for a task run, whose branch is
// the task's).
var restartKinds = []struct {
	name    string
	id      run.Identity
	running bool
	branch  string
}{
	{"implementation", implIdentity(), true, ""},
	{"ops implementation", opsIdentity(func(i *run.Identity) { i.Ops = true }), true, ""},
	{"aws-apply implementation", opsIdentity(func(i *run.Identity) { i.AWSApply = true }), true, ""},
	{"ansible-apply implementation", opsIdentity(func(i *run.Identity) { i.AnsibleApply = true }), true, ""},
	{"follow-up", run.Identity{Family: run.TaskFollowUp, Project: "sillage", Variant: "claude-opus", TaskID: 5,
		GordonTaskID: 5, CommentID: 77, CommentKind: "c"}, true, ""},
	{"ask follow-up", run.Identity{Family: run.TaskFollowUp, Project: "sillage", Variant: "claude-opus", TaskID: 5,
		GordonTaskID: 5, MessageID: 78}, true, ""},
	{"wake", run.Identity{Family: run.TaskWake, Project: "sillage", Variant: "claude-opus", TaskID: 5, GordonTaskID: 5,
		Wake: 2}, true, ""},
	{"triage", run.Identity{Family: run.AlertTriage, Project: "sillage", Variant: "claude-opus", TaskID: 5,
		GordonTaskID: 5, Batch: 3}, true, ""},
	{"review", run.Identity{Family: run.PRReview, Project: "sillage", Workspace: "sillage", Variant: "claude-opus",
		Reviewer: "pr-challenger", GordonTaskID: 5, PR: 12, HeadSHA: restartHead}, false, ""},
	{"conflict", run.Identity{Family: run.PRConflict, Project: "sillage", Workspace: "sillage", Variant: "claude-opus",
		GordonTaskID: 5, PR: 12, HeadSHA: restartHead, HeadRef: restartHeadRef, Episode: "base1-" + restartHead[:7]},
		false, restartHeadRef},
	{"pull request follow-up", run.Identity{Family: run.PRFollowUp, Project: "sillage", Workspace: "sillage",
		Variant: "claude-opus", GordonTaskID: 5, PR: 12, HeadRef: restartHeadRef, CommentID: 99, CommentKind: "c"},
		false, restartHeadRef},
}

// TestCommandRestartEachKind: a restart of a failed run of each kind
// (every implementation mode included) deletes its failed Kelos Task, then submits the same identity one
// retry on, under that name and branch, with the failed run's profile
// and stored Task, then posts its start notice; a task run makes the
// task running again, a pull request run leaves its status.
func TestCommandRestartEachKind(t *testing.T) {
	for _, k := range restartKinds {
		t.Run(k.name, func(t *testing.T) {
			last := failedRun(k.id)
			if last.Name == "" || strings.Contains(last.Name, "retry") {
				t.Fatalf("failed run name %q", last.Name)
			}
			st := route.State{Task: openTask(nil, "claude-opus"), LatestRun: last}
			d, fd := decideCmd(t, router(), event.Command{Name: event.CommandRestart}, st, rowStatus(route.StatusWaitingOnYou))
			expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
			want := k.id
			want.Retry = 1
			if len(fd.Runs) != 1 {
				t.Fatalf("runs %+v, want one", fd.Runs)
			}
			rn := fd.Runs[0]
			if rn.Name != last.Name+"-retry1" || rn.Name != want.Name() || rn.Identity != want ||
				rn.Branch != want.Branch() || !reflect.DeepEqual(rn.Profile, last.Profile) || rn.RestartOf != last.Task {
				t.Errorf("run %+v, want %s on %q from the failed run's Task and profile", rn, want.Name(), want.Branch())
			}
			if k.branch != "" && rn.Branch != k.branch {
				t.Errorf("branch %q, want the pull request's head %q", rn.Branch, k.branch)
			}
			del := "delete-run-task:kelos/kelos-agents/" + last.Name + ":41"
			submit := "submit-task:kelos/kelos-agents/" + rn.Name
			if got, w := keys(fd.Actions), []string{del, submit, "post-notice:task/5:start:" + rn.Name}; !slices.Equal(got, w) {
				t.Fatalf("actions %v, want %v", got, w)
			}
			if fd.Actions[1].After != del || fd.Actions[2].After != submit {
				t.Errorf("submission waits for %q, notice for %q", fd.Actions[1].After, fd.Actions[2].After)
			}
			switch {
			case k.running && (d.StatusChange == nil || d.StatusChange.Status != route.StatusRunning ||
				!slices.Equal(d.StatusChange.From, route.OpenStatuses)):
				t.Errorf("status change %+v, want running from an open status", d.StatusChange)
			case !k.running && d.StatusChange != nil:
				t.Errorf("status change %+v, want none for a pull request run", d.StatusChange)
			}
		})
	}
}

// TestCommandRestartCountsRetries: a run already restarted (by a limit
// restart or an earlier restart command) restarts one retry on, never
// back at the first, so a restart never resets the limit restarts' cap.
func TestCommandRestartCountsRetries(t *testing.T) {
	id := implIdentity()
	id.Retry = 3
	_, fd := decideCmd(t, router(), event.Command{Name: event.CommandRestart},
		route.State{Task: openTask(nil, "claude-opus"), LatestRun: failedRun(id)}, replay.Ledger{})
	if len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-sillage-impl-opus-retry4" || fd.Runs[0].Identity.Retry != 4 {
		t.Fatalf("runs %+v, want retry 4", fd.Runs)
	}
}

// TestCommandRestartRemovesStaleAgentError: the failed run's agent-error
// label comes off once the restart is submitted, as a start's does.
func TestCommandRestartRemovesStaleAgentError(t *testing.T) {
	st := route.State{Task: openTask([]string{"agent-error"}, "claude-opus"), LatestRun: failedRun(implIdentity())}
	_, fd := decideCmd(t, router(), event.Command{Name: event.CommandRestart}, st, replay.Ledger{})
	submit := "submit-task:kelos/kelos-agents/grdn-5-sillage-impl-opus-retry1"
	want := []string{"delete-run-task:kelos/kelos-agents/grdn-5-sillage-impl-opus:41", submit,
		"remove-label:task/5:agent-error", "post-notice:task/5:start:grdn-5-sillage-impl-opus-retry1"}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	if fd.Actions[2].After != submit {
		t.Errorf("the removal waits for %q, want the submission", fd.Actions[2].After)
	}
}

// TestCommandRestartRefusals: a restart is refused, with no run and no
// write, on a task that never ran, while a run is live, after a run that
// did not fail or whose Task was pruned, on a closed, deleted or
// archived task, on an unapproved proposal, under the no-agent label,
// for an ops, aws-apply or ansible-apply run an ask sent, and when its
// name is too long; the same restart again is a duplicate; an unread
// latest run is retried.
func TestCommandRestartRefusals(t *testing.T) {
	failed := failedRun(implIdentity())
	with := func(f func(*route.LatestRun)) *route.LatestRun {
		l := *failed
		f(&l)
		return &l
	}
	retry := implIdentity()
	retry.Retry = 1
	opsID := implIdentity()
	opsID.Ops = true
	long := implIdentity()
	long.Variant = strings.Repeat("v", run.MaxNameLength)
	done := openTask(nil, "claude-opus")
	done.Done = true
	unapproved := &route.AgentSubtasks{Nested: true, Own: route.ProposalProposed}
	waiting := rowStatus(route.StatusWaitingOnYou)
	cases := []struct {
		name    string
		task    *event.Task
		last    *route.LatestRun
		sub     *route.AgentSubtasks
		key     string
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"unread", openTask(nil), nil, nil, "", waiting, route.Retry, route.ReasonStateUnavailable},
		{"never ran", openTask(nil), &route.LatestRun{}, nil, "", rowStatus(route.StatusBacklog), route.Ignore, route.ReasonNeverRan},
		{"still running", openTask(nil), with(func(l *route.LatestRun) { l.Finished, l.Phase = false, kelos.PhaseRunning }),
			nil, "", rowStatus(route.StatusRunning), route.Ignore, route.ReasonRunLive},
		{"an implementation run live", openTask(nil), failed, nil, "", replay.Ledger{Runs: []route.RunRecord{liveRun}},
			route.Ignore, route.ReasonRunLive},
		{"succeeded", openTask(nil), with(func(l *route.LatestRun) { l.Phase = kelos.PhaseSucceeded }), nil, "", waiting,
			route.Ignore, route.ReasonRunNotFailed},
		{"pruned", openTask(nil), with(func(l *route.LatestRun) { l.Task = nil }), nil, "", waiting, route.Ignore,
			route.ReasonRunPruned},
		{"done", done, failed, nil, "", waiting, route.Ignore, route.ReasonTaskDone},
		{"won't do", openTask(nil), failed, nil, "", rowStatus(route.StatusWontDo), route.Ignore, route.ReasonTaskDone},
		{"deleted", openTask(nil), failed, nil, "", replay.Ledger{Deleted: []int64{5}}, route.Ignore, route.ReasonTaskDeleted},
		{"archived", openTask(nil), failed, nil, "", replay.Ledger{Archived: []int64{5}}, route.Ignore, route.ReasonTaskArchived},
		{"unapproved proposal", openTask(nil), failed, unapproved, "", waiting, route.Ignore, route.ReasonProposalNotApproved},
		{"no-agent label", openTask([]string{"no-agent"}), failed, nil, "", waiting, route.Ignore, route.ReasonNoAgentLabel},
		{"an ask's restart of an ops run", openTask(nil), failedRun(opsID), nil, event.AskKeyPrefix + "restart_task-r1",
			waiting, route.Ignore, route.ReasonOpsNotOwner},
		{"an ask's restart of an aws-apply run", openTask(nil),
			failedRun(opsIdentity(func(i *run.Identity) { i.AWSApply = true })), nil, event.AskKeyPrefix + "restart_task-r1",
			waiting, route.Ignore, route.ReasonOpsNotOwner},
		{"an ask's restart of an ansible-apply run", openTask(nil),
			failedRun(opsIdentity(func(i *run.Identity) { i.AnsibleApply = true })), nil,
			event.AskKeyPrefix + "restart_task-r1", waiting, route.Ignore, route.ReasonOpsNotOwner},
		{"name too long", openTask(nil), failedRun(long), nil, "", waiting, route.Ignore, route.ReasonRestartNameTooLong},
		{"restarted already", openTask(nil), failed, nil, "", replay.Ledger{Runs: []route.RunRecord{{Name: retry.Name(),
			Exists: true, Family: run.TaskImplement}}}, route.Duplicate, route.ReasonRunExists},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := route.State{Task: c.task, LatestRun: c.last, AgentSubtasks: c.sub}
			restart, send := event.Command{Name: event.CommandRestart, Key: c.key}, cmd
			if strings.HasPrefix(c.key, event.AskKeyPrefix) {
				send = askCmd
			}
			d := router().DecideAuthenticated(send(t, restart), st, c.led)
			var fd route.FamilyDecision
			if len(d.Families) == 1 {
				fd = d.Families[0]
			}
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("runs %+v, actions %v, status %+v: want none", fd.Runs, keys(fd.Actions), d.StatusChange)
			}
		})
	}
}

// TestCommandRestartOfAnOpsRunByTheOwner: the owner's restart of an ops
// run (the web app's) restarts it, as the owner's start starts one.
func TestCommandRestartOfAnOpsRunByTheOwner(t *testing.T) {
	id := implIdentity()
	id.Ops = true
	_, fd := decideCmd(t, router(), event.Command{Name: event.CommandRestart, Key: event.WebKeyPrefix + "r1"},
		route.State{Task: openTask(nil, "claude-opus"), LatestRun: failedRun(id)}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
	if len(fd.Runs) != 1 || !fd.Runs[0].Identity.Ops || fd.Runs[0].Identity.Retry != 1 {
		t.Errorf("runs %+v, want the ops run's first restart", fd.Runs)
	}
}

// TestCommandRestartStartRuleRefusals: the owner's restart of an ops
// task's failed run is refused, as its start is, when the task names no
// known target or its target does not cover its project; nothing runs.
func TestCommandRestartStartRuleRefusals(t *testing.T) {
	id := implIdentity()
	id.Ops = true
	for _, c := range []struct {
		name   string
		task   *event.Task
		reason string
	}{
		{"no target", opsFresh(hollingsworthID, ""), route.ReasonOpsTargetUnknown},
		{"project uncovered", opsFresh(vigieID, profile.TargetCluster), route.ReasonOpsNotCovered},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := opsRouter().DecideAuthenticated(webCmd(t, event.Command{Name: event.CommandRestart}),
				route.State{Task: c.task, LatestRun: failedRun(id)}, replay.Ledger{})
			fd := family(t, d)
			expectFamily(t, fd, run.TaskCommand, route.Ignore, c.reason)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("runs %+v, actions %v, status %+v: want none", fd.Runs, keys(fd.Actions), d.StatusChange)
			}
		})
	}
}

// TestRestartableIsRestartFamilies: every family of RestartFamilies is
// restartable; a model-free run, a post-merge steps run and an unknown
// family are not.
func TestRestartableIsRestartFamilies(t *testing.T) {
	for _, f := range route.RestartFamilies {
		if !route.Restartable(string(f)) {
			t.Errorf("Restartable(%q) = false, want true", f)
		}
	}
	for _, f := range []string{"pr-open", "post-merge-steps", "", "task-implement-x"} {
		if route.Restartable(f) {
			t.Errorf("Restartable(%q) = true, want false", f)
		}
	}
}
