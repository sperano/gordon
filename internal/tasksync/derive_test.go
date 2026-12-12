package tasksync

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

const (
	hollingsworthID = 3
	taskID          = 40
	opsLabel        = "ops"
	awsLabel        = "aws-apply"
	ansibleLabel    = "ansible-apply"
)

// config is the defaults with the label modes on for hollingsworth.
func config() profile.Config {
	cfg := profile.Defaults()
	cfg.Policy.OpsLabel, cfg.Policy.OpsOwner = opsLabel, "eric"
	cfg.Policy.OpsProjects = []string{"hollingsworth"}
	cfg.Policy.AWSApplyLabel, cfg.Policy.AWSApplyOwner = awsLabel, "eric"
	cfg.Policy.AWSApplyProjects = []string{"hollingsworth"}
	cfg.Policy.AnsibleApplyLabel, cfg.Policy.AnsibleApplyOwner = ansibleLabel, "eric"
	cfg.Policy.AnsibleApplyProjects = []string{"hollingsworth"}
	return cfg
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
		{"do", []string{"in progress"}, store.TaskRow{Mode: store.ModeDo}},
		{"discuss with flags", []string{"discuss", LocalLabel, ManualStepsLabel},
			store.TaskRow{Mode: store.ModeDiscuss, Local: true, ManualSteps: true}},
		{"ops", []string{opsLabel}, store.TaskRow{Mode: store.ModeOps}},
		{"aws-apply", []string{awsLabel}, store.TaskRow{Mode: store.ModeAWSApply}},
		{"ansible-apply", []string{ansibleLabel}, store.TaskRow{Mode: store.ModeAnsibleApply}},
		{"cluster triage", []string{"cluster-triage"},
			store.TaskRow{Mode: store.ModeDo, Origin: store.OriginClusterTriage}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tk := event.Task{ID: taskID, ProjectID: hollingsworthID, Title: "T", Description: "<p>D</p>",
				Labels: c.labels, Assignees: []string{"claude-opus"},
				Relations: event.Relations{Parents: []event.Related{{ID: 1}}}}
			row, rels := Derive(cfg, proj, tk)
			want := c.want
			want.VikunjaID, want.Project, want.Title, want.Agent = taskID, "hollingsworth", "T", "claude-opus"
			want.Description = ptr("<p>D</p>")
			if !reflect.DeepEqual(row, want) {
				t.Fatalf("row = %+v, want %+v", row, want)
			}
			if wantRels := []store.TaskRelation{{Task: taskID, Kind: store.RelationParent, Other: 1}}; !reflect.DeepEqual(rels, wantRels) {
				t.Fatalf("relations = %+v, want %+v", rels, wantRels)
			}
		})
	}
}

// TestDeriveLeavesTheStatus: no label, bucket or done flag gives a
// status; Gordon's decisions own it.
func TestDeriveLeavesTheStatus(t *testing.T) {
	cfg := config()
	proj, _ := cfg.Project(hollingsworthID)
	for name, tk := range map[string]event.Task{
		"won't do":      {Done: true, Labels: []string{route.WontDoLabel}},
		"action needed": {Labels: []string{"action-needed", "pr open"}, Buckets: []string{"Review"}},
		"queued":        {Labels: []string{"in progress", "queued"}, Buckets: []string{"Doing"}},
		"projected":     {Labels: []string{"gordon:running"}, Buckets: []string{"Doing"}},
	} {
		tk.ID, tk.ProjectID = taskID, hollingsworthID
		if row, _ := Derive(cfg, proj, tk); row.Status != "" {
			t.Errorf("%s: status %q, want none", name, row.Status)
		}
	}
}

func ptr(s string) *string { return &s }

// TestDeriveDropsNULs: the description fills a text column, which
// refuses NUL: they are dropped, the rest kept.
func TestDeriveDropsNULs(t *testing.T) {
	cfg := config()
	proj, _ := cfg.Project(hollingsworthID)
	row, _ := Derive(cfg, proj, event.Task{ID: taskID, ProjectID: hollingsworthID, Description: "<p>a\x00b</p>"})
	if row.Description == nil || *row.Description != "<p>ab</p>" {
		t.Fatalf("description %v, want <p>ab</p>", row.Description)
	}
}

// TestDeriveLeavesAnEmptyDescriptionUnset: an empty Vikunja description
// (or one of NULs only) does not set the row's, so a later one fills it.
func TestDeriveLeavesAnEmptyDescriptionUnset(t *testing.T) {
	cfg := config()
	proj, _ := cfg.Project(hollingsworthID)
	for _, d := range []string{"", "\x00"} {
		if row, _ := Derive(cfg, proj, event.Task{ID: taskID, ProjectID: hollingsworthID, Description: d}); row.Description != nil {
			t.Errorf("description %q: row's %q, want nil", d, *row.Description)
		}
	}
}

// TestDeriveAutoMerge: the auto-merge flag is the policy's auto-merge
// label as its trusted creator made it; the label by anyone else, or with
// no label or creator configured, leaves it off.
func TestDeriveAutoMerge(t *testing.T) {
	trusted := config()
	label, creator := trusted.Policy.AutoMergeLabel, trusted.Policy.AutoMergeLabelCreator
	noLabel, noCreator := config(), config()
	noLabel.Policy.AutoMergeLabel = ""
	noCreator.Policy.AutoMergeLabelCreator = ""
	cases := []struct {
		name     string
		cfg      profile.Config
		creators []string
		want     bool
	}{
		{"trusted creator", trusted, []string{creator}, true},
		{"trusted among others", trusted, []string{"mallory", creator}, true},
		{"another creator", trusted, []string{"mallory"}, false},
		{"no label", trusted, nil, false},
		{"no label configured", noLabel, []string{creator}, false},
		{"no creator configured", noCreator, []string{creator}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			proj, _ := c.cfg.Project(hollingsworthID)
			tk := event.Task{ID: taskID, ProjectID: hollingsworthID, Title: "T"}
			if c.creators != nil {
				tk.Labels, tk.LabelCreators = []string{label}, map[string][]string{label: c.creators}
			}
			if row, _ := Derive(c.cfg, proj, tk); row.AutoMerge != c.want {
				t.Fatalf("AutoMerge = %t, want %t", row.AutoMerge, c.want)
			}
		})
	}
}
