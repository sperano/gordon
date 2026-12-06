package tasksync

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

const (
	hollingsworthID = 3
	taskID          = 40
	opsLabel        = "ops"
	queuedLabel     = "queued"
	awsLabel        = "aws-apply"
	ansibleLabel    = "ansible-apply"
)

// config is the defaults with the ops mode on for hollingsworth and a
// queued label.
func config() profile.Config {
	cfg := profile.Defaults()
	cfg.Policy.OpsLabel, cfg.Policy.OpsOwner = opsLabel, "eric"
	cfg.Policy.OpsProjects = []string{"hollingsworth"}
	cfg.Policy.QueuedLabel = queuedLabel
	cfg.Policy.AWSApplyLabel, cfg.Policy.AWSApplyOwner = awsLabel, "eric"
	cfg.Policy.AWSApplyProjects = []string{"hollingsworth"}
	cfg.Policy.AnsibleApplyLabel, cfg.Policy.AnsibleApplyOwner = ansibleLabel, "eric"
	cfg.Policy.AnsibleApplyProjects = []string{"hollingsworth"}
	return cfg
}

func TestStatus(t *testing.T) {
	blocker := []event.Related{{ID: 9}}
	doneBlocker := []event.Related{{ID: 9, Done: true}}
	cases := []struct {
		name      string
		task      event.Task
		want      store.TaskStatus
		blockedBy []event.Related
	}{
		{"won't do over done", event.Task{Done: true, Labels: []string{WontDoLabel}}, store.StatusWontDo, nil},
		{"won't do undone", event.Task{Labels: []string{WontDoLabel, "in progress"}}, store.StatusWontDo, nil},
		{"done", event.Task{Done: true, Labels: []string{"action-needed"}}, store.StatusDone, nil},
		{"action needed over review", event.Task{Labels: []string{"action-needed", "pr open"}, Buckets: []string{"Review"}},
			store.StatusWaitingOnYou, nil},
		{"review bucket", event.Task{Labels: []string{"in progress"}, Buckets: []string{"Review"}}, store.StatusReview, nil},
		{"pr open", event.Task{Labels: []string{"in progress", "pr open"}, Buckets: []string{"Doing"}}, store.StatusReview, nil},
		{"queued label", event.Task{Labels: []string{"in progress", queuedLabel}, Buckets: []string{"Doing"}},
			store.StatusQueued, nil},
		{"queued label, not started", event.Task{Labels: []string{queuedLabel}, Buckets: []string{"To-Do"}},
			store.StatusQueued, nil},
		{"started with an open blocker", event.Task{Buckets: []string{"Doing"}}, store.StatusQueued, blocker},
		{"started, blocker done", event.Task{Buckets: []string{"Doing"}}, store.StatusRunning, doneBlocker},
		{"in progress", event.Task{Labels: []string{"in progress"}, Buckets: []string{"To-Do"}}, store.StatusRunning, nil},
		{"doing", event.Task{Buckets: []string{"Doing"}}, store.StatusRunning, nil},
		{"to-do", event.Task{Buckets: []string{"To-Do"}}, store.StatusBacklog, nil},
		{"blocked backlog", event.Task{}, store.StatusBacklog, blocker},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.task.Relations.BlockedBy = c.blockedBy
			if got := Status(config().Policy, c.task); got != c.want {
				t.Fatalf("Status = %q, want %q", got, c.want)
			}
		})
	}
}

// TestStatusIgnoresEmptyPolicyNames: a policy without a queued label or
// buckets reads no label or bucket of an empty title.
func TestStatusIgnoresEmptyPolicyNames(t *testing.T) {
	var p profile.Policy
	tk := event.Task{Labels: []string{""}, Buckets: []string{""}}
	if got := Status(p, tk); got != store.StatusBacklog {
		t.Fatalf("Status = %q, want backlog", got)
	}
}

func TestAgent(t *testing.T) {
	cfg := config()
	if got := Agent(cfg, event.Task{Assignees: []string{"eric", "claude-sonnet", "claude-opus"}}); got != "claude-sonnet" {
		t.Fatalf("Agent = %q, want the first agent assignee", got)
	}
	if got := Agent(cfg, event.Task{Assignees: []string{"eric"}}); got != "" {
		t.Fatalf("Agent of a task without an agent = %q", got)
	}
}

func TestRelations(t *testing.T) {
	tk := event.Task{ID: taskID, Relations: event.Relations{
		Parents: []event.Related{{ID: 1}}, Subtasks: []event.Related{{ID: 2}},
		BlockedBy: []event.Related{{ID: 3}}, Blocking: []event.Related{{ID: 4}}, Related: []event.Related{{ID: 5}},
	}}
	want := []store.TaskRelation{
		{Task: taskID, Kind: store.RelationParent, Other: 1},
		{Task: 2, Kind: store.RelationParent, Other: taskID},
		{Task: taskID, Kind: store.RelationBlockedBy, Other: 3},
		{Task: 4, Kind: store.RelationBlockedBy, Other: taskID},
		{Task: taskID, Kind: store.RelationRelated, Other: 5},
	}
	if got := Relations(tk); !reflect.DeepEqual(got, want) {
		t.Fatalf("Relations = %+v, want %+v", got, want)
	}
	if got := Relations(event.Task{ID: taskID}); got != nil {
		t.Fatalf("Relations of an unrelated task = %+v", got)
	}
}

func TestDerive(t *testing.T) {
	cfg := config()
	proj, _ := cfg.Project(hollingsworthID)
	cases := []struct {
		name   string
		labels []string
		want   store.TaskRow
	}{
		{"do", []string{"in progress"}, store.TaskRow{Status: store.StatusRunning, Mode: store.ModeDo}},
		{"discuss with flags", []string{"discuss", LocalLabel, ManualStepsLabel},
			store.TaskRow{Status: store.StatusBacklog, Mode: store.ModeDiscuss, Local: true, ManualSteps: true}},
		{"ops", []string{opsLabel}, store.TaskRow{Status: store.StatusBacklog, Mode: store.ModeOps}},
		{"aws-apply", []string{awsLabel}, store.TaskRow{Status: store.StatusBacklog, Mode: store.ModeAWSApply}},
		{"ansible-apply", []string{ansibleLabel}, store.TaskRow{Status: store.StatusBacklog, Mode: store.ModeAnsibleApply}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tk := event.Task{ID: taskID, ProjectID: hollingsworthID, Title: "T", Labels: c.labels,
				Assignees: []string{"claude-opus"}, Relations: event.Relations{Parents: []event.Related{{ID: 1}}}}
			row, rels := Derive(cfg, proj, tk)
			want := c.want
			want.VikunjaID, want.Project, want.Title, want.Agent = taskID, "hollingsworth", "T", "claude-opus"
			if row != want {
				t.Fatalf("row = %+v, want %+v", row, want)
			}
			if wantRels := []store.TaskRelation{{Task: taskID, Kind: store.RelationParent, Other: 1}}; !reflect.DeepEqual(rels, wantRels) {
				t.Fatalf("relations = %+v, want %+v", rels, wantRels)
			}
		})
	}
}

// TestTaskModesCoverEveryStartMode: each mode a start can run in has a
// task mode the schema accepts.
func TestTaskModesCoverEveryStartMode(t *testing.T) {
	modes := []profile.Mode{profile.ModeImplement, profile.ModeDiscuss}
	for _, lm := range config().LabelModes() {
		modes = append(modes, lm.Mode)
	}
	for _, m := range modes {
		if _, ok := taskModes[m]; !ok {
			t.Errorf("start mode %q has no task mode", m)
		}
	}
}
