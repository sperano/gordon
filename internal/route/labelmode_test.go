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

// The aws-apply mode of values-hollingsworth.yaml (awsApply), written out.
const (
	awsApplyLabel          = "aws-apply"
	awsApplyProfile        = "aws-apply-operator"
	awsApplyServiceAccount = "kelos-aws-apply"
)

// awsApplyRouter is opsRouter() with the aws-apply mode on for
// hollingsworth too.
func awsApplyRouter() route.Router {
	r := opsRouter()
	r.Config.AWSApplyProfile = awsApplyProfile
	r.Config.Profiles[awsApplyProfile] = profile.Profile{ServiceAccount: awsApplyServiceAccount,
		Capabilities: []profile.Capability{profile.GitHubWrite, profile.GitHubReadOnly, profile.AWSApply}}
	r.Config.Policy.AWSApplyLabel, r.Config.Policy.AWSApplyOwner = awsApplyLabel, opsOwner
	r.Config.Policy.AWSApplyProjects = []string{"hollingsworth"}
	return r
}

func TestAWSApplyStartDispatchesTheAWSApplyRun(t *testing.T) {
	d := awsApplyRouter().DecideAuthenticated(startedBy(t, task(opsTask, hollingsworthID, []string{awsApplyLabel}, "claude-opus"), opsOwner),
		route.State{Task: createdBy(opsOwner, hollingsworthID, awsApplyLabel)}, queuedRow)
	fd := d.Families[0]
	expectFamily(t, fd, run.TaskImplement, route.Dispatch, "")
	if len(fd.Runs) != 1 {
		t.Fatalf("runs %+v", fd.Runs)
	}
	rn := fd.Runs[0]
	if rn.Name != "grdn-5-hollingsworth-aws-apply-opus" || rn.Branch != "kelos/task-5" ||
		!rn.Identity.AWSApply || rn.Identity.Ops || rn.Profile.Mode != profile.ModeAWSApply ||
		rn.Profile.Profile != awsApplyProfile || rn.Profile.ServiceAccount != awsApplyServiceAccount ||
		!slices.Contains(rn.Profile.Capabilities, profile.AWSApply) {
		t.Fatalf("aws-apply run %+v", rn)
	}
	plain := router().DecideAuthenticated(startedBy(t, task(opsTask, hollingsworthID, nil, "claude-opus"), opsOwner),
		route.State{Task: createdBy(opsOwner, hollingsworthID)}, queuedRow).Families[0]
	if got, want := kinds(fd.Actions), kinds(plain.Actions); !slices.Equal(got, want) {
		t.Fatalf("aws-apply actions %v, implementation's %v", got, want)
	}
}

func TestAWSApplyStartNeedsTheOwner(t *testing.T) {
	cases := []struct {
		name, creator, doer, reason string
	}{
		{"agent creator", "claude-opus", opsOwner, route.ReasonAWSApplyCreator},
		{"agent doer", opsOwner, "claude-opus", route.ReasonAWSApplyDoer},
		{"synthetic, no doer", opsOwner, "", route.ReasonAWSApplyDoer},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := awsApplyRouter().DecideAuthenticated(startedBy(t, task(opsTask, hollingsworthID, []string{awsApplyLabel}, "claude-opus"), c.doer),
				route.State{Task: createdBy(c.creator, hollingsworthID, awsApplyLabel)}, queuedRow)
			fd := d.Families[0]
			expectFamily(t, fd, run.TaskImplement, route.Ignore, c.reason)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 {
				t.Fatalf("refused aws-apply start has runs %+v actions %v", fd.Runs, keys(fd.Actions))
			}
		})
	}
}

// TestLabelModePrecedence: the discuss label is inert under a label
// mode; the labels of two modes covering the project start nothing, even
// the owner's; a label whose mode does not cover the project is an
// ordinary label.
func TestLabelModePrecedence(t *testing.T) {
	opsOnly := awsApplyRouter()
	opsOnly.Config.Policy.AWSApplyProjects = []string{"vigie"}
	cases := []struct {
		name    string
		r       route.Router
		labels  []string
		outcome route.Outcome
		reason  string
		run     string
	}{
		{"the discuss label is inert under aws-apply", awsApplyRouter(), []string{awsApplyLabel, "discuss"}, route.Dispatch, "",
			"grdn-5-hollingsworth-aws-apply-opus"},
		{"the discuss label does not settle two modes", awsApplyRouter(), []string{opsLabel, awsApplyLabel, "discuss"},
			route.Ignore, route.ReasonConflictingModes, ""},
		{"ops and aws-apply", awsApplyRouter(), []string{opsLabel, awsApplyLabel}, route.Ignore, route.ReasonConflictingModes, ""},
		{"aws-apply uncovered", opsOnly, []string{opsLabel, awsApplyLabel}, route.Dispatch, "", "grdn-5-hollingsworth-ops-opus"},
		{"aws-apply off", opsRouter(), []string{awsApplyLabel}, route.Dispatch, "", "grdn-5-hollingsworth-impl-opus"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.r.DecideAuthenticated(startedBy(t, task(opsTask, hollingsworthID, c.labels, "claude-opus"), opsOwner),
				route.State{Task: createdBy(opsOwner, hollingsworthID, c.labels...)}, queuedRow)
			fd := d.Families[0]
			if fd.Outcome != c.outcome || fd.Reason != c.reason {
				t.Fatalf("%s/%q, want %s/%q", fd.Outcome, fd.Reason, c.outcome, c.reason)
			}
			var names []string
			for _, rn := range fd.Runs {
				names = append(names, rn.Name)
			}
			if want := []string{c.run}; c.run != "" && !slices.Equal(names, want) || c.run == "" && len(names) != 0 {
				t.Fatalf("runs %v, want %q", names, c.run)
			}
		})
	}
}

// TestBlockedAWSApplyStartDispatches: as an ops start, the owner's start
// of a blocked aws-apply task submits at once.
func TestBlockedAWSApplyStartDispatches(t *testing.T) {
	tk := createdBy(opsOwner, hollingsworthID, awsApplyLabel)
	tk.Relations.BlockedBy = []event.Related{{ID: 9, ProjectID: hollingsworthID}}
	d := awsApplyRouter().DecideAuthenticated(startedBy(t, task(opsTask, hollingsworthID, []string{awsApplyLabel}, "claude-opus"), opsOwner),
		route.State{Task: tk}, queuedRow)
	fd := d.Families[0]
	expectFamily(t, fd, run.TaskImplement, route.Dispatch, "")
	if len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-hollingsworth-aws-apply-opus" {
		t.Fatalf("blocked aws-apply start runs %+v", fd.Runs)
	}
}

// TestTaskMode: the mode a start runs in, whoever started it: the label
// mode covering the project (the discuss label is inert), the first
// one's with two conflicting labels, else implementation.
func TestTaskMode(t *testing.T) {
	r := awsApplyRouter()
	hollingsworth, _ := r.Config.Project(hollingsworthID)
	vigie, _ := r.Config.Project(vigieID)
	cases := []struct {
		name   string
		proj   profile.Project
		labels []string
		want   profile.Mode
	}{
		{"no label", hollingsworth, nil, profile.ModeImplement},
		{"the discuss label is inert", hollingsworth, []string{opsLabel, "discuss"}, profile.ModeOps},
		{"the discuss label alone", hollingsworth, []string{"discuss"}, profile.ModeImplement},
		{"ops", hollingsworth, []string{opsLabel}, profile.ModeOps},
		{"aws-apply", hollingsworth, []string{awsApplyLabel}, profile.ModeAWSApply},
		{"conflict takes the configured first mode", hollingsworth, []string{awsApplyLabel, opsLabel}, profile.ModeOps},
		{"uncovered project", vigie, []string{opsLabel}, profile.ModeImplement},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := r.TaskMode(c.proj, event.Task{ID: opsTask, ProjectID: c.proj.VikunjaID, Labels: c.labels}); got != c.want {
				t.Fatalf("TaskMode = %q, want %q", got, c.want)
			}
		})
	}
}

// TestStartedRowWinsOverLabelModes pins that an update of a task whose
// row says it started starts nothing before any label mode is judged:
// conflicting modes, an ops creator not the owner.
func TestStartedRowWinsOverLabelModes(t *testing.T) {
	running := replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: opsTask, Status: route.StatusRunning}}}
	cases := []struct {
		name    string
		r       route.Router
		labels  []string
		creator string
	}{
		{"ops and aws-apply", awsApplyRouter(), []string{opsLabel, awsApplyLabel}, opsOwner},
		{"ops and ansible-apply", ansibleApplyRouter(), []string{opsLabel, ansibleApplyLabel}, opsOwner},
		{"ops by another creator", opsRouter(), []string{opsLabel}, "claude-opus"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.r.DecideAuthenticated(startedBy(t, task(opsTask, hollingsworthID, c.labels, "claude-opus"), c.creator),
				route.State{Task: createdBy(c.creator, hollingsworthID, c.labels...)}, running)
			expectFamily(t, d.Families[0], run.TaskImplement, route.Ignore, route.ReasonNoStartWaiting)
		})
	}
}
