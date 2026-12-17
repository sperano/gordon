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

// decideDo decides a do command stored as inbox row id on the fresh
// task t.
func decideDo(t *testing.T, r route.Router, id int64, tk *event.Task, led replay.Ledger) (route.Decision, route.FamilyDecision) {
	t.Helper()
	return decideMessage(t, r, event.CommandDo, id, tk, led)
}

// decideMessage decides message command name (a do or a plan) stored as
// inbox row id on the fresh task t.
func decideMessage(t *testing.T, r route.Router, name event.CommandName, id int64, tk *event.Task,
	led replay.Ledger) (route.Decision, route.FamilyDecision) {
	t.Helper()
	d := cmd(t, event.Command{Name: name, Text: "also cover the README"})
	d.InboxID = id
	dec := r.DecideAuthenticated(d, route.State{Task: tk}, led)
	return dec, family(t, dec)
}

// TestCommandDoModes: a do starts the follow-up of the task's mode, on
// the branch once the task row shows its start happened or its pull
// request is open (never from the in-progress label), named after the
// message, with its start notice and no reaction.
func TestCommandDoModes(t *testing.T) {
	const branch, runName = "kelos/task-5", "grdn-5-sillage-followup-msg42"
	cases := []struct {
		name   string
		labels []string
		status string
		family run.Family
		branch string
	}{
		{"answer", nil, "", run.TaskFollowUpAnswer, ""},
		{"answer on a backlog row", nil, route.StatusBacklog, run.TaskFollowUpAnswer, ""},
		{"answer on a queued row", nil, route.StatusQueued, run.TaskFollowUpAnswer, ""},
		{"the in-progress label is not read", []string{"in progress"}, route.StatusBacklog, run.TaskFollowUpAnswer, ""},
		{"answer on a done row", nil, route.StatusDone, run.TaskFollowUpAnswer, ""},
		{"follow-up while running", nil, route.StatusRunning, run.TaskFollowUp, branch},
		{"follow-up in review", nil, route.StatusReview, run.TaskFollowUp, branch},
		{"follow-up waiting on the owner", nil, route.StatusWaitingOnYou, run.TaskFollowUp, branch},
		{"follow-up with the pr open label", []string{"pr open"}, route.StatusBacklog, run.TaskFollowUp, branch},
		{"discuss", []string{"discuss"}, route.StatusRunning, run.TaskFollowUpDiscuss, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			led := replay.Ledger{}
			if c.status != "" {
				led = rowStatus(c.status)
			}
			d, fd := decideDo(t, router(), messageID, fresh(5, 136, c.labels, "claude-opus"), led)
			expectFamily(t, fd, c.family, route.Dispatch, "")
			if len(fd.Runs) != 1 || fd.Runs[0].Name != runName || fd.Runs[0].Branch != c.branch {
				t.Fatalf("runs %+v, want %s on %q", fd.Runs, runName, c.branch)
			}
			if id := fd.Runs[0].Identity; id.MessageID != messageID || id.CommentID != 0 {
				t.Errorf("identity %+v, want message %d and no comment", id, messageID)
			}
			want := []string{"submit-task:kelos/kelos-agents/" + runName, "post-notice:vikunja/task/5:start:" + runName}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Errorf("actions %v, want %v", got, want)
			}
			if d.StatusChange == nil || d.StatusChange.Status != route.StatusRunning {
				t.Errorf("status change %+v, want running", d.StatusChange)
			}
		})
	}
}

// TestCommandDoGates: on a running row, a do on a task with one agent
// follows up on its branch (a discuss task answers read-only, a done one
// answers without the branch); the no-agent label, no agent and two
// agents refuse it, writing nothing: no reaction, no unanswered notice.
func TestCommandDoGates(t *testing.T) {
	done := fresh(5, 136, nil, "claude-opus")
	done.Done = true
	cases := []struct {
		name    string
		task    *event.Task
		family  run.Family
		outcome route.Outcome
		reason  string
		branch  string
	}{
		{"assigned", fresh(5, 136, nil, "claude-opus"), run.TaskFollowUp, route.Dispatch, "", "kelos/task-5"},
		{"discuss", fresh(5, 136, []string{"discuss"}, "claude-opus"), run.TaskFollowUpDiscuss, route.Dispatch, "", ""},
		{"done", done, run.TaskFollowUpAnswer, route.Dispatch, "", ""},
		{"no agent", fresh(5, 136, []string{"no-agent"}, "claude-opus"), run.TaskFollowUp, route.Ignore, route.ReasonNoAgentLabel, ""},
		{"unassigned", fresh(5, 136, nil), run.TaskFollowUp, route.Ignore, route.ReasonNoAgentAssignee, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideDo(t, router(), messageID, c.task, rowStatus(route.StatusRunning))
			expectFamily(t, fd, c.family, c.outcome, c.reason)
			if c.outcome != route.Dispatch {
				if len(fd.Runs) != 0 || len(fd.Actions) != 0 || d.StatusChange != nil {
					t.Errorf("runs %+v, actions %v, status %+v; want none", fd.Runs, keys(fd.Actions), d.StatusChange)
				}
				return
			}
			if len(fd.Runs) != 1 || fd.Runs[0].Branch != c.branch || fd.Runs[0].Identity.Variant != "claude-opus" ||
				fd.Runs[0].Identity.Family != c.family {
				t.Errorf("runs %+v, want one %s run of claude-opus on %q", fd.Runs, c.family, c.branch)
			}
		})
	}
}

// TestCommandDoWithoutAnInboxRow: a do decided off no inbox row (a
// replayed body, a caller that built the delivery itself) has no id to
// name a run after, and is refused rather than named after zero.
func TestCommandDoWithoutAnInboxRow(t *testing.T) {
	d, fd := decideDo(t, router(), 0, fresh(5, 136, nil, "claude-opus"), replay.Ledger{})
	expectFamily(t, fd, run.TaskFollowUpAnswer, route.Reject, route.ReasonNoMessageID)
	if len(fd.Runs) != 0 || len(fd.Actions) != 0 || d.StatusChange != nil {
		t.Errorf("decision %+v, want nothing done", d)
	}
}

// TestCommandDoRunsOnce: the same message decided again finds its run,
// and its request handled.
func TestCommandDoRunsOnce(t *testing.T) {
	const runName = "grdn-5-sillage-followup-msg42"
	tk := fresh(5, 136, nil, "claude-opus")
	_, fd := decideDo(t, router(), messageID, tk,
		replay.Ledger{Runs: []route.RunRecord{{Name: runName, Active: true, Family: run.TaskFollowUpAnswer, TaskID: 5, Message: messageID}}})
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

// TestCommandDoReads: a do reads its fresh task, as an owner request.
func TestCommandDoReads(t *testing.T) {
	ev, err := event.Parse(cmd(t, event.Command{Name: event.CommandDo, Text: "x"}))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := router().Reads(ev), (route.Reads{Task: 5, OwnerRequest: true}); got != want {
		t.Errorf("reads %+v, want %+v", got, want)
	}
}

// TestCommandRetractMessage: a retract takes back the queued follow-up
// of the message it names, or of every queued message, a comment's and a
// Gordon message's alike.
func TestCommandRetractMessage(t *testing.T) {
	byComment := queuedFollowUp("grdn-5-sillage-followup-cmt9001", run.TaskFollowUp, 9001)
	byMessage := route.RunRecord{Name: "grdn-5-sillage-followup-msg42", Active: true, Family: run.TaskFollowUp,
		TaskID: 5, Message: 42}
	other := route.RunRecord{Name: "grdn-5-sillage-followup-msg43", Active: true, Family: run.TaskFollowUpAnswer,
		TaskID: 5, Message: 43}
	started := route.RunRecord{Name: "grdn-5-sillage-followup-msg44", Active: true, Exists: true,
		Family: run.TaskFollowUp, TaskID: 5, Message: 44}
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

// TestCommandPlanIsADiscussAnswer: a plan is answered read-only in plan
// mode whatever the task's mode or state, named after its message, with
// its start notice, no reaction and the do's status change.
func TestCommandPlanIsADiscussAnswer(t *testing.T) {
	const runName = "grdn-5-sillage-followup-msg42"
	done := fresh(5, 136, nil, "claude-opus")
	done.Done = true
	cases := []struct {
		name   string
		task   *event.Task
		status string
		want   string
	}{
		{"not started", fresh(5, 136, nil, "claude-opus"), "", route.StatusRunning},
		{"running", fresh(5, 136, nil, "claude-opus"), route.StatusRunning, route.StatusRunning},
		{"in review", fresh(5, 136, []string{"pr open"}, "claude-opus"), route.StatusReview, route.StatusRunning},
		{"discuss", fresh(5, 136, []string{"discuss"}, "claude-opus"), route.StatusWaitingOnYou, route.StatusRunning},
		{"closed", done, route.StatusDone, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			led := replay.Ledger{}
			if c.status != "" {
				led = rowStatus(c.status)
			}
			d, fd := decideMessage(t, router(), event.CommandPlan, messageID, c.task, led)
			expectFamily(t, fd, run.TaskFollowUpDiscuss, route.Dispatch, "")
			if len(fd.Runs) != 1 || fd.Runs[0].Name != runName || fd.Runs[0].Branch != "" {
				t.Fatalf("runs %+v, want %s without a branch", fd.Runs, runName)
			}
			if r := fd.Runs[0]; r.Identity.MessageID != messageID || r.Identity.CommentID != 0 ||
				r.Profile.Mode != profile.ModeDiscuss {
				t.Errorf("run %+v, want message %d, no comment, mode discuss", r, messageID)
			}
			want := []string{"submit-task:kelos/kelos-agents/" + runName, "post-notice:vikunja/task/5:start:" + runName}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Errorf("actions %v, want %v", got, want)
			}
			switch {
			case c.want == "" && d.StatusChange != nil:
				t.Errorf("status change %+v, want none", d.StatusChange)
			case c.want != "" && (d.StatusChange == nil || d.StatusChange.Status != c.want):
				t.Errorf("status change %+v, want %s", d.StatusChange, c.want)
			}
		})
	}
}

// TestCommandPlanBlockers: a plan is refused as a do is, writing nothing.
func TestCommandPlanBlockers(t *testing.T) {
	cases := []struct {
		name    string
		task    *event.Task
		id      int64
		outcome route.Outcome
		reason  string
	}{
		{"no inbox row", fresh(5, 136, nil, "claude-opus"), 0, route.Reject, route.ReasonNoMessageID},
		{"no agent label", fresh(5, 136, []string{"no-agent"}, "claude-opus"), messageID, route.Ignore, route.ReasonNoAgentLabel},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideMessage(t, router(), event.CommandPlan, c.id, c.task, replay.Ledger{})
			expectFamily(t, fd, run.TaskFollowUpDiscuss, c.outcome, c.reason)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("decision %+v, want nothing done", d)
			}
		})
	}
}

// TestCommandDoFromAnAsk: an ask's do for the owner, on its row under its
// key, resumes a task waiting on the owner as the owner's own do does:
// the follow-up on its branch, named after the message; an ask's plan is
// a read-only discuss answer; the no-agent label refuses it alike.
func TestCommandDoFromAnAsk(t *testing.T) {
	cases := []struct {
		name    event.CommandName
		labels  []string
		family  run.Family
		outcome route.Outcome
		reason  string
		branch  string
	}{
		{event.CommandDo, nil, run.TaskFollowUp, route.Dispatch, "", "kelos/task-5"},
		{event.CommandPlan, nil, run.TaskFollowUpDiscuss, route.Dispatch, "", ""},
		{event.CommandDo, []string{"no-agent"}, run.TaskFollowUp, route.Ignore, route.ReasonNoAgentLabel, ""},
	}
	for _, c := range cases {
		d := askCmd(t, event.Command{Key: event.AskKeyPrefix + "send_do-r1", Name: c.name, Text: "go ahead"})
		d.InboxID = messageID
		dec := router().DecideAuthenticated(d, route.State{Task: fresh(5, 136, c.labels, "claude-opus")},
			rowStatus(route.StatusWaitingOnYou))
		fd := family(t, dec)
		expectFamily(t, fd, c.family, c.outcome, c.reason)
		if c.outcome != route.Dispatch {
			if len(fd.Runs) != 0 {
				t.Errorf("%s %v: runs %+v, want none", c.name, c.labels, fd.Runs)
			}
			continue
		}
		if len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-sillage-followup-msg42" || fd.Runs[0].Branch != c.branch {
			t.Errorf("%s: runs %+v, want the message's follow-up on %q", c.name, fd.Runs, c.branch)
		}
	}
}
