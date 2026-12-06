package route_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// cmdKey is the idempotency key of the commands these tests send.
const cmdKey = "k1"

// cmd is a stored command delivery of name on task 5.
func cmd(t *testing.T, c event.Command) event.Delivery {
	t.Helper()
	if c.Key == "" {
		c.Key = cmdKey
	}
	if c.Task == 0 {
		c.Task = 5
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return event.Delivery{Source: event.SourceCommand, Body: raw}
}

// inBucket is a fresh task of project 136 in bucket.
func inBucket(bucket string, labels []string, assignees ...string) *event.Task {
	return &event.Task{ID: 5, ProjectID: 136, Labels: labels, Assignees: assignees, Buckets: []string{bucket}}
}

// liveRun is task 5's active implementation run.
var liveRun = route.RunRecord{Name: "vik-5-sillage-impl-opus", Active: true, Exists: true, Family: run.VikunjaImplement, TaskID: 5}

func decideCmd(t *testing.T, r route.Router, c event.Command, st route.State, led replay.Ledger) (route.Decision, route.FamilyDecision) {
	t.Helper()
	d := r.DecideAuthenticated(cmd(t, c), st, led)
	if len(d.Families) != 1 {
		return d, route.FamilyDecision{}
	}
	return d, d.Families[0]
}

// claimed are the actions of task 5's implementation run started by a
// command, after its assignment (if any): the submission, then its claim.
var claimed = []string{"submit-task:kelos/kelos-agents/vik-5-sillage-impl-opus", "add-label:vikunja/task/5:in progress",
	"move-bucket:vikunja/task/5:Doing", "post-notice:vikunja/task/5:start:vik-5-sillage-impl-opus"}

// rowStatus is a ledger with task 5's row in status.
func rowStatus(status string, runs ...route.RunRecord) replay.Ledger {
	return replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: 5, Status: status}}, Runs: runs}
}

func TestCommandStart(t *testing.T) {
	start := event.Command{Name: event.CommandStart}
	blocked := inBucket("To-Do", nil, "claude-opus")
	blocked.Relations.BlockedBy = []event.Related{{ID: 7, ProjectID: 136}}
	cases := []struct {
		name    string
		c       event.Command
		st      route.State
		led     replay.Ledger
		outcome route.Outcome
		reason  string
		actions []string
	}{
		{"assigns the project default, then starts", start, route.State{Task: inBucket("To-Do", nil), DefaultAgent: "claude-opus"},
			replay.Ledger{}, route.Dispatch, "", append([]string{"assign:vikunja/task/5:claude-opus"}, claimed...)},
		{"assigns the agent given over the default", event.Command{Name: event.CommandStart, Agent: "gpt-sol"},
			route.State{Task: inBucket("To-Do", nil), DefaultAgent: "claude-opus"}, replay.Ledger{}, route.Dispatch, "",
			[]string{"assign:vikunja/task/5:gpt-sol", "submit-task:kelos/kelos-agents/vik-5-sillage-impl-sol",
				"add-label:vikunja/task/5:in progress", "move-bucket:vikunja/task/5:Doing",
				"post-notice:vikunja/task/5:start:vik-5-sillage-impl-sol"}},
		{"an assigned agent starts", start, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
			replay.Ledger{}, route.Dispatch, "", claimed},
		{"the same agent given starts", event.Command{Name: event.CommandStart, Agent: "claude-opus"},
			route.State{Task: inBucket("To-Do", nil, "claude-opus")}, replay.Ledger{}, route.Dispatch, "", claimed},
		{"a card already in Doing starts", start, route.State{Task: inBucket("Doing", nil, "claude-opus")},
			rowStatus(route.StatusBacklog), route.Dispatch, "", claimed},
		{"the in-progress label is not read", start, route.State{Task: inBucket("Doing", []string{"in progress"}, "claude-opus")},
			rowStatus(route.StatusBacklog), route.Dispatch, "", claimed},
		{"a queued row starts again", start, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
			rowStatus(route.StatusQueued), route.Dispatch, "", claimed},
		{"a reopened task starts", start, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
			rowStatus(route.StatusDone), route.Dispatch, "", claimed},
		{"an open blocker waits", start, route.State{Task: blocked}, replay.Ledger{}, route.Act, route.ReasonBlocked, nil},
		{"an open blocker waits after the assignment", start, route.State{Task: func() *event.Task {
			b := *blocked
			b.Assignees = nil
			return &b
		}(), DefaultAgent: "claude-opus"}, replay.Ledger{}, route.Act, route.ReasonBlocked, []string{"assign:vikunja/task/5:claude-opus"}},
		{"a run that still exists", start, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
			replay.Ledger{Runs: []route.RunRecord{{Name: liveRun.Name, Exists: true, Family: run.VikunjaImplement, TaskID: 5}}},
			route.Duplicate, route.ReasonRunExists, nil},
		{"a run that still exists is not assigned either", start, route.State{Task: inBucket("To-Do", nil), DefaultAgent: "claude-opus"},
			replay.Ledger{Runs: []route.RunRecord{{Name: liveRun.Name, Exists: true, Family: run.VikunjaImplement, TaskID: 5}}},
			route.Duplicate, route.ReasonRunExists, nil},
		{"a discuss task starts its discuss run", start, route.State{Task: inBucket("To-Do", []string{"discuss"}, "claude-opus")},
			replay.Ledger{}, route.Dispatch, "", []string{"submit-task:kelos/kelos-agents/vik-5-sillage-discuss-opus",
				"add-label:vikunja/task/5:in progress", "move-bucket:vikunja/task/5:Doing",
				"post-notice:vikunja/task/5:start:vik-5-sillage-discuss-opus"}},
		{"no agent and no default", start, route.State{Task: inBucket("To-Do", nil)},
			replay.Ledger{}, route.Ignore, route.ReasonNoAgentAssignee, nil},
		{"an unknown agent", event.Command{Name: event.CommandStart, Agent: "eric"}, route.State{Task: inBucket("To-Do", nil)},
			replay.Ledger{}, route.Reject, route.ReasonUnknownAgent, nil},
		{"another agent given", event.Command{Name: event.CommandStart, Agent: "gpt-sol"},
			route.State{Task: inBucket("To-Do", nil, "claude-opus")}, replay.Ledger{}, route.Conflict, route.ReasonOtherAgent, nil},
		{"two agents", start, route.State{Task: inBucket("To-Do", nil, "claude-opus", "gpt-sol")},
			replay.Ledger{}, route.Conflict, route.ReasonMultipleAgents, nil},
		{"done", start, route.State{Task: &event.Task{ID: 5, ProjectID: 136, Done: true}},
			replay.Ledger{}, route.Ignore, route.ReasonTaskDone, nil},
		{"running", start, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
			rowStatus(route.StatusRunning), route.Ignore, route.ReasonInProgress, nil},
		{"in review", start, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
			rowStatus(route.StatusReview), route.Ignore, route.ReasonInProgress, nil},
		{"waiting on the owner", start, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
			rowStatus(route.StatusWaitingOnYou), route.Ignore, route.ReasonInProgress, nil},
		{"no-agent", start, route.State{Task: inBucket("To-Do", []string{"no-agent"}, "claude-opus")},
			replay.Ledger{}, route.Ignore, route.ReasonNoAgentLabel, nil},
		{"a live run", start, route.State{Task: inBucket("To-Do", nil, "claude-opus")},
			replay.Ledger{Runs: []route.RunRecord{liveRun}}, route.Duplicate, route.ReasonRunActive, nil},
		{"unconfigured project", start, route.State{Task: &event.Task{ID: 5, ProjectID: 99}},
			replay.Ledger{}, route.Ignore, route.ReasonProjectNotConfigured, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), c.c, c.st, c.led)
			if c.reason == route.ReasonProjectNotConfigured {
				expect(t, d, c.outcome, c.reason)
				return
			}
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, nonNil(c.actions)) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
			if d.Requeue != nil {
				t.Errorf("requeue %v, want none", d.Requeue)
			}
		})
	}
}

// TestCommandStartOrder: the run waits for the assignment it needs, and
// its claim for its submission; the claim's label and move are skipped
// only on a task done since, not on a card in the backlog.
func TestCommandStartOrder(t *testing.T) {
	_, fd := decideCmd(t, router(), event.Command{Name: event.CommandStart},
		route.State{Task: inBucket("To-Do", nil), DefaultAgent: "claude-opus"}, replay.Ledger{})
	if len(fd.Actions) != 5 || len(fd.Runs) != 1 || fd.Runs[0].Name != "vik-5-sillage-impl-opus" {
		t.Fatalf("actions %v, runs %+v", keys(fd.Actions), fd.Runs)
	}
	assign, submit := fd.Actions[0], fd.Actions[1]
	if assign.After != "" || submit.After != assign.Key {
		t.Errorf("assign waits %q, submit %q: want the submission after the assignment", assign.After, submit.After)
	}
	for _, a := range fd.Actions[2:] {
		if a.After != submit.Key {
			t.Errorf("%s waits for %q, want the submission", a.Key, a.After)
		}
	}
	if label, move := fd.Actions[2], fd.Actions[3]; label.Detail != route.DetailUnlessDone || move.Detail != "" {
		t.Errorf("label detail %q, move detail %q: want unless-done and none", label.Detail, move.Detail)
	}
	_, fd = decideCmd(t, router(), event.Command{Name: event.CommandStart},
		route.State{Task: inBucket("To-Do", nil, "claude-opus")}, replay.Ledger{})
	if fd.Actions[0].After != "" {
		t.Errorf("an assigned task's submission waits for %q, want nothing", fd.Actions[0].After)
	}
}

// TestCommandStartChainParent: a chain parent is still started by its
// move into Doing, which the chain acts on.
func TestCommandStartChainParent(t *testing.T) {
	start := event.Command{Name: event.CommandStart}
	cases := []struct {
		name     string
		st       route.State
		outcome  route.Outcome
		reason   string
		actions  []string
		requeued bool
	}{
		{"assigns, then moves", route.State{Task: inBucket("To-Do", []string{"chain"}), DefaultAgent: "claude-opus"},
			route.Act, "", []string{"assign:vikunja/task/5:claude-opus", "move-bucket:vikunja/task/5:Doing"}, false},
		{"moves", route.State{Task: inBucket("To-Do", []string{"chain"}, "claude-opus")},
			route.Act, "", []string{"move-bucket:vikunja/task/5:Doing"}, false},
		{"one already in Doing is requeued", route.State{Task: inBucket("Doing", []string{"chain"}, "claude-opus")},
			route.Act, route.ReasonRequeued, nil, true},
		{"one in Doing without its agent is assigned and moved", route.State{Task: inBucket("Doing", []string{"chain"}),
			DefaultAgent: "claude-opus"}, route.Act, "", []string{"assign:vikunja/task/5:claude-opus", "move-bucket:vikunja/task/5:Doing"}, false},
		{"no agent", route.State{Task: inBucket("To-Do", []string{"chain"})}, route.Ignore, route.ReasonNoAgentAssignee, nil, false},
		{"a discuss chain parent starts its discuss run", route.State{Task: inBucket("To-Do", []string{"chain", "discuss"}, "claude-opus")},
			route.Dispatch, "", []string{"submit-task:kelos/kelos-agents/vik-5-sillage-discuss-opus",
				"add-label:vikunja/task/5:in progress", "move-bucket:vikunja/task/5:Doing",
				"post-notice:vikunja/task/5:start:vik-5-sillage-discuss-opus"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), start, c.st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, nonNil(c.actions)) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
			if len(fd.Actions) == 2 && fd.Actions[1].After != fd.Actions[0].Key {
				t.Errorf("the move waits for %q, want the assignment", fd.Actions[1].After)
			}
			var want []route.Requeue
			if c.requeued {
				want = []route.Requeue{{TaskID: 5, ProjectID: 136, Depth: 1}}
			}
			if !slices.Equal(d.Requeue, want) {
				t.Errorf("requeue %v, want %v", d.Requeue, want)
			}
			switch {
			case c.outcome == route.Dispatch:
				if d.StatusChange == nil || d.StatusChange.Status != route.StatusRunning {
					t.Errorf("status change %+v, want running: the command dispatched the run", d.StatusChange)
				}
			case d.StatusChange != nil:
				t.Errorf("status change %+v, want none: the move's update decides it", d.StatusChange)
			}
		})
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func TestCommandStartRefusesLabelModes(t *testing.T) {
	tk := &event.Task{ID: 5, ProjectID: hollingsworthID, Labels: []string{opsLabel}, Assignees: []string{"claude-opus"},
		Buckets: []string{"To-Do"}, CreatedBy: opsOwner}
	_, fd := decideCmd(t, awsApplyRouter(), event.Command{Name: event.CommandStart}, route.State{Task: tk}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonLabelModeStart)
	tk.Labels = []string{opsLabel, awsApplyLabel}
	_, fd = decideCmd(t, awsApplyRouter(), event.Command{Name: event.CommandStart}, route.State{Task: tk}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonConflictingModes)
}

func TestCommandNeedsFreshStateAndRunsOnce(t *testing.T) {
	r, c := router(), event.Command{Name: event.CommandCancel}
	d, _ := decideCmd(t, r, c, route.State{}, replay.Ledger{})
	expect(t, d, route.Retry, route.ReasonStateUnavailable)
	key := "command/task/5/" + cmdKey
	d, _ = decideCmd(t, r, c, route.State{Task: inBucket("Doing", nil)}, replay.Ledger{Requests: []string{key}})
	expect(t, d, route.Duplicate, route.ReasonRequestHandled)
	d, _ = decideCmd(t, r, c, route.State{Task: inBucket("Doing", nil)}, replay.Ledger{Deliveries: []string{key}})
	expect(t, d, route.Duplicate, route.ReasonRedelivery)
	if d.DeliveryKey != key || d.RequestKey != key {
		t.Errorf("keys %q/%q, want %q", d.DeliveryKey, d.RequestKey, key)
	}
}

func TestCommandCancel(t *testing.T) {
	live := replay.Ledger{Runs: []route.RunRecord{liveRun}}
	stop := []string{"cancel-run:vikunja/task/5", "remove-label:vikunja/task/5:in progress",
		"post-notice:vikunja/task/5:stop:" + liveRun.Name}
	toBacklog := "move-bucket:vikunja/task/5:To-Do"
	stopAndMove := append(slices.Clone(stop), toBacklog)
	cases := []struct {
		name    string
		tk      *event.Task
		led     replay.Ledger
		outcome route.Outcome
		reason  string
		actions []string
		status  string
	}{
		{"stops a run in Doing and moves its card to the backlog", inBucket("Doing", []string{"in progress"}, "claude-opus"), live,
			route.Act, "", stopAndMove, route.StatusBacklog},
		{"stops a run whose card is in the backlog", inBucket("To-Do", nil, "claude-opus"), live,
			route.Act, "", stop, route.StatusBacklog},
		{"drops a start waiting for its blockers and moves its card to the backlog", inBucket("Doing", nil, "claude-opus"),
			rowStatus(route.StatusQueued), route.Act, route.ReasonBlocked, []string{toBacklog}, route.StatusBacklog},
		{"drops a start waiting for its blockers whose card is in the backlog", inBucket("To-Do", nil, "claude-opus"),
			rowStatus(route.StatusQueued), route.Act, route.ReasonBlocked, nil, route.StatusBacklog},
		{"no live run", inBucket("Doing", nil, "claude-opus"), rowStatus(route.StatusRunning),
			route.Ignore, route.ReasonNoLiveAgent, nil, ""},
		{"in review", inBucket("Doing", nil, "claude-opus"), rowStatus(route.StatusReview, liveRun),
			route.Ignore, route.ReasonPROpen, nil, ""},
		{"the pr open label is not read", inBucket("Doing", []string{"pr open"}, "claude-opus"), live,
			route.Act, "", stopAndMove, route.StatusBacklog},
		{"done", &event.Task{ID: 5, ProjectID: 136, Done: true}, live,
			route.Ignore, route.ReasonTaskDone, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), event.Command{Name: event.CommandCancel}, route.State{Task: c.tk}, c.led)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, nonNil(c.actions)) {
				t.Errorf("actions %v, want %v", got, c.actions)
			}
			if n := len(fd.Actions); n > 1 && fd.Actions[n-1].Key == toBacklog && fd.Actions[n-1].After != fd.Actions[0].Key {
				t.Errorf("the move waits for %q, want the cancellation %q", fd.Actions[n-1].After, fd.Actions[0].Key)
			}
			if d.Requeue != nil {
				t.Errorf("requeue %+v, want none", d.Requeue)
			}
			got := ""
			if d.StatusChange != nil {
				got = d.StatusChange.Status
				if !reflect.DeepEqual(d.StatusChange.From, route.OpenStatuses) {
					t.Errorf("status from %v, want the open statuses", d.StatusChange.From)
				}
			}
			if got != c.status {
				t.Errorf("status %q, want %q", got, c.status)
			}
		})
	}
}

func TestCommandCancelWithoutBacklogBucketLeavesTheCard(t *testing.T) {
	r := router()
	r.Config.Policy.BacklogBucket = ""
	_, fd := decideCmd(t, r, event.Command{Name: event.CommandCancel},
		route.State{Task: inBucket("Doing", nil, "claude-opus")}, replay.Ledger{Runs: []route.RunRecord{liveRun}})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := []string{"cancel-run:vikunja/task/5", "remove-label:vikunja/task/5:in progress",
		"post-notice:vikunja/task/5:stop:" + liveRun.Name}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Errorf("actions %v, want %v", got, want)
	}
}

func TestCommandClose(t *testing.T) {
	r := queuedRouter()
	_, fd := decideCmd(t, r, event.Command{Name: event.CommandClose}, route.State{Task: inBucket("To-Do", nil)}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	want := []string{"add-label:vikunja/task/5:Won't Do", "mark-done:vikunja/task/5"}
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	if fd.Actions[0].After != "" || fd.Actions[1].After != fd.Actions[0].Key {
		t.Errorf("waits %q, %q: want the label first, then done", fd.Actions[0].After, fd.Actions[1].After)
	}

	tk := inBucket("Doing", []string{"in progress", r.Config.Policy.QueuedLabel}, "claude-opus")
	_, fd = decideCmd(t, r, event.Command{Name: event.CommandClose}, route.State{Task: tk}, replay.Ledger{Runs: []route.RunRecord{liveRun}})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if len(fd.Actions) != 4 {
		t.Fatalf("actions %v, want the cancel, the queued label's removal, the label and done", keys(fd.Actions))
	}
	cancel, queued, label, done := fd.Actions[0], fd.Actions[1], fd.Actions[2], fd.Actions[3]
	if cancel.Key != "cancel-run:vikunja/task/5" || cancel.Detail != liveRun.Name {
		t.Errorf("cancel %+v, want task 5's live run %s", cancel, liveRun.Name)
	}
	if queued.Value != r.Config.Policy.QueuedLabel || queued.After != cancel.Key {
		t.Errorf("queued removal %+v, want the queued label after the cancel", queued)
	}
	if label.Key != "add-label:vikunja/task/5:Won't Do" || label.After != cancel.Key || done.After != label.Key {
		t.Errorf("label %+v, done %+v: want the label after the cancel, done after the label", label, done)
	}

	_, fd = decideCmd(t, r, event.Command{Name: event.CommandClose}, route.State{Task: &event.Task{ID: 5, ProjectID: 136, Done: true}}, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Ignore, route.ReasonTaskDone)
}

func TestWordCommand(t *testing.T) {
	cases := []struct {
		body string
		want event.CommandName
		ok   bool
	}{
		{"<p>/gordon start</p>", event.CommandStart, true},
		{"/gordon cancel", event.CommandCancel, true},
		{"<p> /gordon   close </p>", event.CommandClose, true},
		{"<p>/gordon re-review</p>", event.CommandReReview, true},
		{"<p>/gordon merge-when-green</p>", event.CommandMergeWhenGreen, true},
		{"<p>/gordon run-steps</p>", event.CommandRunSteps, true},
		{"<p>/gordon set-relation</p>", event.CommandSetRelation, false},
		{"<p>/gordon status</p>", "status", false},
		{"<p>/gordon start now</p>", "", false},
		{"<p>/gordonx start</p>", "", false},
		{"<p>start</p>", "", false},
		{"<p>/gordon Start</p>", "", false},
	}
	for _, c := range cases {
		got, ok := route.WordCommand(c.body, "/gordon")
		if ok != c.ok || (c.ok && got != c.want) {
			t.Errorf("WordCommand(%q) = %q, %v; want %q, %v", c.body, got, ok, c.want, c.ok)
		}
	}
}

func TestOneWordCommentSendsTheCommand(t *testing.T) {
	r := router()
	st := route.State{Task: inBucket("To-Do", nil, "claude-opus")}
	d := r.Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, "<p>/gordon start</p>", "eric"), st, replay.Ledger{})
	fd := family(t, d)
	expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
	want := append([]string{"react:vikunja/comment/9:eyes"}, claimed...)
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Errorf("actions %v, want %v", got, want)
	}
}

// TestOneWordCommentWithLeadingBlanks: a word command with blanks after
// its paragraph tag, which WordCommand accepts, is sent as the command,
// not taken for an implicit comment.
func TestOneWordCommentWithLeadingBlanks(t *testing.T) {
	r := router()
	st := route.State{Task: inBucket("To-Do", nil, "claude-opus")}
	d := r.Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, "<p> /gordon start </p>", "eric"), st, replay.Ledger{})
	fd := family(t, d)
	expectFamily(t, fd, run.TaskCommand, route.Dispatch, "")
	want := append([]string{"react:vikunja/comment/9:eyes"}, claimed...)
	if got := keys(fd.Actions); !slices.Equal(got, want) {
		t.Errorf("actions %v, want %v", got, want)
	}
	d = r.Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, "<p> /gordon start</p>", "mallory"), st, replay.Ledger{})
	expect(t, d, route.Reject, route.ReasonNotOwner)
}

func TestOneWordCommentRefusalIsUnanswered(t *testing.T) {
	r := router()
	cases := []struct {
		name    string
		sent    map[string]any
		now     *event.Task
		outcome route.Outcome
		reason  string
	}{
		{"refused", task(5, 136, nil), inBucket("Doing", nil), route.Ignore, route.ReasonNoLiveAgent},
		{"unknown project", task(5, 99, nil), nil, route.Ignore, route.ReasonProjectNotConfigured},
		{"moved out since", task(5, 136, nil), &event.Task{ID: 5, ProjectID: 99}, route.Stale, route.ReasonProjectNotConfigured},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := r.Decide(comment(t, c.sent, 9, "<p>/gordon cancel</p>", "eric"), route.State{Task: c.now}, replay.Ledger{})
			fd := family(t, d)
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			want := []string{"react:vikunja/comment/9:eyes", "post-notice:vikunja/task/5:unanswered:9:" + c.reason}
			if got := keys(fd.Actions); !slices.Equal(got, want) {
				t.Errorf("actions %v, want %v", got, want)
			}
		})
	}
}

func TestOneWordCommentGuards(t *testing.T) {
	r := router()
	sent := task(5, 136, nil, "claude-opus")
	d := r.Decide(comment(t, sent, 9, "<p>/gordon start</p>", "mallory"), route.State{}, replay.Ledger{})
	expect(t, d, route.Reject, route.ReasonNotOwner)
	d = r.Decide(comment(t, sent, 9, "<p>/gordon start</p>", "eric"), route.State{}, replay.Ledger{})
	expect(t, d, route.Retry, route.ReasonStateUnavailable)
	handled := replay.Ledger{Requests: []string{"vikunja/comment/9"}}
	d = r.Decide(comment(t, sent, 9, "<p>/gordon start</p>", "eric"), route.State{Task: inBucket("To-Do", nil, "claude-opus")}, handled)
	expect(t, d, route.Duplicate, route.ReasonRequestHandled)
	// More than one word is a follow-up, not a command.
	d = r.Decide(comment(t, sent, 9, "<p>/gordon start over</p>", "eric"), route.State{Task: fresh(5, 136, nil, "claude-opus")}, replay.Ledger{})
	if fd := family(t, d); fd.Family == run.TaskCommand {
		t.Errorf("a two-word request was a command: %+v", fd)
	}
}

func TestCommandReads(t *testing.T) {
	r := router()
	cases := []struct {
		name event.CommandName
		want route.Reads
	}{
		{event.CommandStart, route.Reads{Task: 5, OwnerRequest: true, ProjectDefaults: true}},
		{event.CommandReReview, route.Reads{Task: 5, OwnerRequest: true, TaskPullRequest: true}},
		{event.CommandCancel, route.Reads{Task: 5, OwnerRequest: true}},
	}
	for _, c := range cases {
		ev, err := event.Parse(cmd(t, event.Command{Name: c.name}))
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Reads(ev); got != c.want {
			t.Errorf("%s reads %+v, want %+v", c.name, got, c.want)
		}
		cev, err := event.Parse(comment(t, task(5, 136, nil), 9, "<p>/gordon "+string(c.name)+"</p>", "eric"))
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Reads(cev); got != c.want {
			t.Errorf("/gordon %s reads %+v, want %+v", c.name, got, c.want)
		}
	}
}
