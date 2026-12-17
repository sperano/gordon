package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// messageID is the inbox row of the do commands these tests send: the
// message's id.
const messageID = 42

// Task 5's runs a do starts: the follow-up named after the message, on
// the task's branch, and the implementation run its start submits.
const (
	followUpName = "grdn-5-sillage-followup-msg42"
	implName     = "grdn-5-sillage-impl-opus"
	taskBranch   = "kelos/task-5"
)

// decideDo decides a do command stored as inbox row id on the fresh
// task t.
func decideDo(t *testing.T, r route.Router, id int64, tk *event.Task, led replay.Ledger) (route.Decision, route.FamilyDecision) {
	t.Helper()
	d := cmd(t, event.Command{Name: event.CommandDo, Text: "also cover the README"})
	d.InboxID = id
	dec := r.DecideAuthenticated(d, route.State{Task: tk}, led)
	return dec, family(t, dec)
}

// decideDoWith is decideDo with the full state st.
func decideDoWith(t *testing.T, r route.Router, st route.State, led replay.Ledger) (route.Decision, route.FamilyDecision) {
	t.Helper()
	d := cmd(t, event.Command{Name: event.CommandDo, Text: "also cover the README"})
	d.InboxID = messageID
	dec := r.DecideAuthenticated(d, st, led)
	return dec, family(t, dec)
}

// expectDoStatus checks the decision's status change: none when status is
// "", else one to status of task 5.
func expectDoStatus(t *testing.T, d route.Decision, status string) {
	t.Helper()
	switch {
	case status == "" && d.StatusChange != nil:
		t.Errorf("status change %+v, want none", d.StatusChange)
	case status != "" && (d.StatusChange == nil || d.StatusChange.Status != status || d.StatusChange.TaskID != 5):
		t.Errorf("status change %+v, want %s of task 5", d.StatusChange, status)
	}
}

// TestCommandDoFollowsUp: a do on a task whose row shows its start
// happened (running, in review, ready to merge, waiting on the owner)
// or whose pull request is open follows up its work on its branch, in
// the follow-up mode, named after the message, with its start notice;
// the task is running.
func TestCommandDoFollowsUp(t *testing.T) {
	cases := []struct {
		name   string
		labels []string
		status string
	}{
		{"running", nil, route.StatusRunning},
		{"in review", nil, route.StatusReview},
		{"ready to merge", nil, route.StatusReadyToMerge},
		{"waiting on the owner", nil, route.StatusWaitingOnYou},
		{"the pr open label on a backlog row", []string{"pr open"}, route.StatusBacklog},
		{"the pr open label without a row", []string{"pr open"}, ""},
		{"the inert discuss label", []string{"discuss"}, route.StatusRunning},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			led := replay.Ledger{}
			if c.status != "" {
				led = rowStatus(c.status)
			}
			d, fd := decideDo(t, router(), messageID, fresh(5, 136, c.labels, "claude-opus"), led)
			expectFamily(t, fd, run.TaskFollowUp, route.Dispatch, "")
			if len(fd.Runs) != 1 || fd.Runs[0].Name != followUpName || fd.Runs[0].Branch != taskBranch {
				t.Fatalf("runs %+v, want %s on %q", fd.Runs, followUpName, taskBranch)
			}
			if r := fd.Runs[0]; r.Identity.Family != run.TaskFollowUp || r.Identity.MessageID != messageID ||
				r.Identity.CommentID != 0 || r.Profile.Mode != profile.ModeFollowUp {
				t.Errorf("run %+v, want a %s run of message %d in mode %s", r, run.TaskFollowUp, messageID, profile.ModeFollowUp)
			}
			want := []string{"submit-task:kelos/kelos-agents/" + followUpName, "post-notice:task/5:start:" + followUpName}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Errorf("actions %v, want %v", got, want)
			}
			expectDoStatus(t, d, route.StatusRunning)
		})
	}
}

// TestCommandDoStartsAnUnstartedTask: a do on an open task not started
// (no row, backlog or queued, never from the in-progress label) is its
// start, as the start command decides it: the implementation run of
// its agent (the project's default assigned first when it has none),
// in the command family, with the start notice; the task is running.
// The message is not quoted as the run's request: its implementation
// run reads it in the transcript.
func TestCommandDoStartsAnUnstartedTask(t *testing.T) {
	cases := []struct {
		name    string
		st      route.State
		status  string
		actions []string
	}{
		{"no row", route.State{Task: fresh(5, 136, nil, "claude-opus")}, "", claimed},
		{"backlog", route.State{Task: fresh(5, 136, nil, "claude-opus")}, route.StatusBacklog, claimed},
		{"queued", route.State{Task: fresh(5, 136, nil, "claude-opus")}, route.StatusQueued, claimed},
		{"the in-progress label is not read", route.State{Task: fresh(5, 136, []string{"in progress"}, "claude-opus")},
			route.StatusBacklog, claimed},
		{"the inert discuss label", route.State{Task: fresh(5, 136, []string{"discuss"}, "claude-opus")},
			route.StatusBacklog, claimed},
		{"the project's default agent assigned", route.State{Task: fresh(5, 136, nil), DefaultAgent: "claude-opus"},
			route.StatusBacklog, append([]string{"assign:task/5:claude-opus"}, claimed...)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			led := replay.Ledger{}
			if c.status != "" {
				led = rowStatus(c.status)
			}
			d, fd := decideDoWith(t, router(), c.st, led)
			expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
			if len(fd.Runs) != 1 || fd.Runs[0].Name != implName || fd.Runs[0].Branch != taskBranch {
				t.Fatalf("runs %+v, want %s on %q", fd.Runs, implName, taskBranch)
			}
			if r := fd.Runs[0]; r.Identity.Family != run.TaskImplement || r.Identity.Variant != "claude-opus" ||
				r.Identity.MessageID != 0 || r.Identity.CommentID != 0 || r.Profile.Mode != profile.ModeImplement {
				t.Errorf("run %+v, want the %s run of claude-opus in mode %s, of no message", r, run.TaskImplement,
					profile.ModeImplement)
			}
			if got := keys(fd.Actions); !slices.Equal(got, c.actions) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
			expectDoStatus(t, d, route.StatusRunning)
			if d.Requeue != nil {
				t.Errorf("requeue %+v, want none", d.Requeue)
			}
		})
	}
}

// TestCommandDoStartWaitsAndChains: on a task not started, a do waits
// for the task's open blockers as a start does (assigning the agent,
// the task queued), and starts a chain parent's chain (the task
// running, requeued).
func TestCommandDoStartWaitsAndChains(t *testing.T) {
	blocked := fresh(5, 136, nil, "claude-opus")
	blocked.Relations.BlockedBy = []event.Related{{ID: 7, ProjectID: 136}}
	unassigned := fresh(5, 136, nil)
	unassigned.Relations.BlockedBy = blocked.Relations.BlockedBy
	cases := []struct {
		name     string
		st       route.State
		reason   string
		actions  []string
		status   string
		requeued bool
	}{
		{"blocked", route.State{Task: blocked}, route.ReasonBlocked, nil, route.StatusQueued, false},
		{"blocked, the agent assigned first", route.State{Task: unassigned, DefaultAgent: "claude-opus"},
			route.ReasonBlocked, []string{"assign:task/5:claude-opus"}, route.StatusQueued, false},
		{"chain parent", route.State{Task: fresh(5, 136, []string{"chain"}, "claude-opus")}, route.ReasonChainStart, nil,
			route.StatusRunning, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideDoWith(t, router(), c.st, rowStatus(route.StatusBacklog))
			expectFamily(t, fd, run.TaskCommand, route.Act, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, nonNil(c.actions)) || len(fd.Runs) != 0 {
				t.Errorf("actions %v runs %+v, want %v and no run", got, fd.Runs, c.actions)
			}
			expectDoStatus(t, d, c.status)
			if got := d.Requeue != nil; got != c.requeued {
				t.Errorf("requeue %+v, want requeued %v", d.Requeue, c.requeued)
			}
		})
	}
}

// TestCommandDoStartRefusals: on a task not started, a do is refused
// as a start is: a closed task (done or won't do, whatever its row and
// labels), the no-agent label, no agent and no default, a proposal the
// owner has not approved, a run still live, a label-mode task (the
// owner's start alone), or an archived row. Nothing is written and the
// status stays.
func TestCommandDoStartRefusals(t *testing.T) {
	done := fresh(5, 136, nil, "claude-opus")
	done.Done = true
	doneLabelled := fresh(5, 136, []string{"pr open", "discuss"}, "claude-opus")
	doneLabelled.Done = true
	wontDo := fresh(5, 136, []string{route.WontDoLabel}, "claude-opus")
	wontDo.Done = true
	cases := []struct {
		name    string
		r       route.Router
		st      route.State
		led     replay.Ledger
		outcome route.Outcome
		reason  string
	}{
		{"done", router(), route.State{Task: done}, rowStatus(route.StatusDone), route.Ignore, route.ReasonTaskDone},
		{"done without a row", router(), route.State{Task: done}, replay.Ledger{}, route.Ignore, route.ReasonTaskDone},
		{"done, row still running", router(), route.State{Task: done}, rowStatus(route.StatusRunning), route.Ignore,
			route.ReasonTaskDone},
		{"done with the pr open and discuss labels", router(), route.State{Task: doneLabelled}, rowStatus(route.StatusDone),
			route.Ignore, route.ReasonTaskDone},
		{"won't do", router(), route.State{Task: wontDo}, rowStatus(route.StatusWontDo), route.Ignore, route.ReasonTaskDone},
		{"no-agent label", router(), route.State{Task: fresh(5, 136, []string{"no-agent"}, "claude-opus")},
			rowStatus(route.StatusBacklog), route.Ignore, route.ReasonNoAgentLabel},
		{"no agent and no default", router(), route.State{Task: fresh(5, 136, nil)}, rowStatus(route.StatusBacklog),
			route.Ignore, route.ReasonNoAgentAssignee},
		{"proposal not approved", router(), route.State{Task: fresh(5, 136, nil, "claude-opus"),
			AgentSubtasks: &route.AgentSubtasks{Nested: true, Own: route.ProposalProposed}}, rowStatus(route.StatusBacklog),
			route.Ignore, route.ReasonProposalNotApproved},
		{"a run still live", router(), route.State{Task: fresh(5, 136, nil, "claude-opus")},
			rowStatus(route.StatusBacklog, liveRun), route.Duplicate, route.ReasonRunActive},
		{"archived", router(), route.State{Task: fresh(5, 136, nil, "claude-opus")}, archived(route.StatusBacklog),
			route.Ignore, route.ReasonTaskArchived},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideDoWith(t, c.r, c.st, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 || d.Requeue != nil {
				t.Errorf("runs %+v, actions %v, requeue %+v; want none", fd.Runs, keys(fd.Actions), d.Requeue)
			}
			expectDoStatus(t, d, "")
		})
	}
}

// TestCommandDoFollowUpGates: on a started task, the no-agent label and
// a task without an agent refuse the follow-up, writing nothing: no
// reaction, no unanswered notice, no status change.
func TestCommandDoFollowUpGates(t *testing.T) {
	cases := []struct {
		name   string
		task   *event.Task
		reason string
	}{
		{"no-agent label", fresh(5, 136, []string{"no-agent"}, "claude-opus"), route.ReasonNoAgentLabel},
		{"unassigned", fresh(5, 136, nil), route.ReasonNoAgentAssignee},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideDo(t, router(), messageID, c.task, rowStatus(route.StatusRunning))
			expectFamily(t, fd, run.TaskFollowUp, route.Ignore, c.reason)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 {
				t.Errorf("runs %+v, actions %v; want none", fd.Runs, keys(fd.Actions))
			}
			expectDoStatus(t, d, "")
		})
	}
}

// TestCommandDoWithoutAnInboxRow: a do decided off no inbox row (a
// replayed body, a caller that built the delivery itself) has no id to
// name a run after, and is rejected rather than named after zero,
// whether the task is started or not.
func TestCommandDoWithoutAnInboxRow(t *testing.T) {
	for _, status := range []string{route.StatusRunning, route.StatusBacklog} {
		t.Run(status, func(t *testing.T) {
			d, fd := decideDo(t, router(), 0, fresh(5, 136, nil, "claude-opus"), rowStatus(status))
			expectFamily(t, fd, run.TaskFollowUp, route.Reject, route.ReasonNoMessageID)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("decision %+v, want nothing done", d)
			}
		})
	}
}

// TestCommandDoRunsOnce: the same message decided again finds its run,
// and its request handled.
func TestCommandDoRunsOnce(t *testing.T) {
	tk := fresh(5, 136, nil, "claude-opus")
	_, fd := decideDo(t, router(), messageID, tk, rowStatus(route.StatusRunning,
		route.RunRecord{Name: followUpName, Active: true, Family: run.TaskFollowUp, TaskID: 5, Message: messageID}))
	if fd.Outcome != route.Duplicate || len(fd.Runs) != 0 || len(fd.Actions) != 0 {
		t.Errorf("family %+v, want a duplicate of the message's run", fd)
	}
	d := cmd(t, event.Command{Name: event.CommandDo, Text: "x"})
	d.InboxID = messageID
	dec := router().DecideAuthenticated(d, route.State{Task: tk}, replay.Ledger{Requests: []string{"command/task/5/" + cmdKey}})
	expect(t, dec, route.Duplicate, route.ReasonRequestHandled)
}

// TestCommandDoNeedsAConfiguredFreshTask: like every command.
func TestCommandDoNeedsAConfiguredFreshTask(t *testing.T) {
	d := cmd(t, event.Command{Name: event.CommandDo, Text: "x"})
	d.InboxID = messageID
	expect(t, router().DecideAuthenticated(d, route.State{}, replay.Ledger{}), route.Retry, route.ReasonStateUnavailable)
	expect(t, router().DecideAuthenticated(d, route.State{Task: fresh(5, 999, nil, "claude-opus")}, replay.Ledger{}),
		route.Ignore, route.ReasonProjectNotConfigured)
}

// TestCommandDoReads: a do reads its fresh task, as an owner request,
// and what a start reads (the project's defaults, the task's own
// proposal): on a task not started it is the start.
func TestCommandDoReads(t *testing.T) {
	ev, err := event.Parse(cmd(t, event.Command{Name: event.CommandDo, Text: "x"}))
	if err != nil {
		t.Fatal(err)
	}
	want := route.Reads{Task: 5, OwnerRequest: true, ProjectDefaults: true, AgentSubtasks: true}
	if got := router().Reads(ev); got != want {
		t.Errorf("reads %+v, want %+v", got, want)
	}
}

// TestCommandRetractMessage: a retract takes back the queued follow-up
// of the message it names, or of every queued message, a comment's and a
// Gordon message's alike; a queued implementation run a do started is
// no message.
func TestCommandRetractMessage(t *testing.T) {
	byComment := queuedFollowUp("grdn-5-sillage-followup-cmt9001", run.TaskFollowUp, 9001)
	byMessage := route.RunRecord{Name: followUpName, Active: true, Family: run.TaskFollowUp, TaskID: 5, Message: 42}
	other := route.RunRecord{Name: "grdn-5-sillage-followup-msg43", Active: true, Family: run.TaskFollowUp,
		TaskID: 5, Message: 43}
	started := route.RunRecord{Name: "grdn-5-sillage-followup-msg44", Active: true, Exists: true,
		Family: run.TaskFollowUp, TaskID: 5, Message: 44}
	queuedImpl := route.RunRecord{Name: implName, Active: true, Family: run.TaskImplement, TaskID: 5}
	cases := []struct {
		name   string
		c      event.Command
		runs   []route.RunRecord
		detail string
	}{
		{"the message named", event.Command{Message: 42}, []route.RunRecord{liveRun, byComment, byMessage, other}, byMessage.Name},
		{"every queued message", event.Command{}, []route.RunRecord{liveRun, byComment, byMessage, other},
			byComment.Name + "," + byMessage.Name + "," + other.Name},
		{"a comment id is not a message id", event.Command{Comment: 42}, []route.RunRecord{liveRun, byMessage}, ""},
		{"a message id is not a comment id", event.Command{Message: 9001}, []route.RunRecord{liveRun, byComment}, ""},
		{"a started message is answering", event.Command{Message: 44}, []route.RunRecord{started}, ""},
		{"a message not queued", event.Command{Message: 99}, []route.RunRecord{liveRun, byMessage}, ""},
		{"a queued start is no message", event.Command{}, []route.RunRecord{queuedImpl}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.c.Name = event.CommandRetract
			_, fd := decideCmd(t, router(), c.c, route.State{Task: openTask(nil, "claude-opus")},
				rowStatus(route.StatusRunning, c.runs...))
			if c.detail == "" {
				expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonNothingQueued)
				return
			}
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if len(fd.Actions) != 1 || fd.Actions[0].Detail != c.detail {
				t.Fatalf("actions %+v, want a retraction of %s", fd.Actions, c.detail)
			}
		})
	}
}

// TestCommandDoFromAnAsk: an ask's do for the owner, on its row under its
// key, resumes a task waiting on the owner as the owner's own do does:
// the follow-up on its branch, named after the message; on a task not
// started it is the start; the no-agent label refuses it alike.
func TestCommandDoFromAnAsk(t *testing.T) {
	cases := []struct {
		name    string
		labels  []string
		status  string
		family  run.Family
		outcome route.Outcome
		reason  string
		run     string
	}{
		{"follow-up", nil, route.StatusWaitingOnYou, run.TaskFollowUp, route.Dispatch, "", followUpName},
		{"start", nil, route.StatusBacklog, run.TaskCommand, route.Dispatch, "", implName},
		{"no-agent label", []string{"no-agent"}, route.StatusWaitingOnYou, run.TaskFollowUp, route.Ignore,
			route.ReasonNoAgentLabel, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := askCmd(t, event.Command{Key: event.AskKeyPrefix + "send_do-r1", Name: event.CommandDo, Text: "go ahead"})
			d.InboxID = messageID
			dec := router().DecideAuthenticated(d, route.State{Task: fresh(5, 136, c.labels, "claude-opus")},
				rowStatus(c.status))
			fd := family(t, dec)
			expectFamily(t, fd, c.family, c.outcome, c.reason)
			if c.outcome != route.Dispatch {
				if len(fd.Runs) != 0 {
					t.Errorf("runs %+v, want none", fd.Runs)
				}
				return
			}
			if len(fd.Runs) != 1 || fd.Runs[0].Name != c.run || fd.Runs[0].Branch != taskBranch {
				t.Errorf("runs %+v, want %s on %q", fd.Runs, c.run, taskBranch)
			}
		})
	}
}

// TestDoOnAnOpsTaskIsTheOwnersStart: a do on an unstarted ops task is
// its start, so an ask's do (the owner's words relayed by an agent, an
// agent's key) starts nothing (ops-not-owner), as the start command's
// would; the owner's own do runs the target's run.
func TestDoOnAnOpsTaskIsTheOwnersStart(t *testing.T) {
	ask := askCmd(t, event.Command{Key: event.AskKeyPrefix + "send_do-r1", Name: event.CommandDo, Text: "go"})
	ask.InboxID = messageID
	d := opsRouter().DecideAuthenticated(ask, route.State{Task: opsFresh(hollingsworthID, profile.TargetCluster)}, queuedRow)
	fd := family(t, d)
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonOpsNotOwner)
	if len(fd.Runs) != 0 || d.Requeue != nil {
		t.Fatalf("ask's do on an ops task: runs %+v, requeue %+v", fd.Runs, d.Requeue)
	}
	_, fd = decideDoWith(t, opsRouter(), route.State{Task: opsFresh(hollingsworthID, profile.TargetCluster)}, queuedRow)
	if fd.Outcome != route.Dispatch || len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-hollingsworth-ops-opus" ||
		fd.Runs[0].Profile.Mode != profile.ModeOps {
		t.Fatalf("owner's do on an ops task: %s/%q runs %+v", fd.Outcome, fd.Reason, fd.Runs)
	}
}
