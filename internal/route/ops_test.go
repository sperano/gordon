package route_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// The ops targets of values-hollingsworth.yaml (clusterOperator,
// awsApply, ansibleApply), written out.
const (
	opsLabel                   = "ops"
	opsOwner                   = "eric"
	opsProfile                 = "cluster-operator"
	opsServiceAccount          = "kelos-cluster-operator"
	awsApplyProfile            = "aws-apply-operator"
	awsApplyServiceAccount     = "kelos-aws-apply"
	ansibleApplyProfile        = "ansible-apply-operator"
	ansibleApplyServiceAccount = "kelos-ansible-apply"
	opsTask                    = 5
	// hollingsworthID and vigieID are the ids of a covered and an
	// uncovered project.
	hollingsworthID = 3
	vigieID         = 103
)

// opsRouter is router() with every ops target on for hollingsworth, each
// with its own profile and ServiceAccount, and the retired label keys
// still set: routing never reads them.
func opsRouter() route.Router {
	r := router()
	c := &r.Config
	c.OpsProfile, c.AWSApplyProfile, c.AnsibleApplyProfile = opsProfile, awsApplyProfile, ansibleApplyProfile
	c.Profiles[opsProfile] = profile.Profile{ServiceAccount: opsServiceAccount,
		Capabilities: []profile.Capability{profile.GitHubWrite, profile.GitHubReadOnly, profile.ClusterRead, profile.ClusterWrite}}
	c.Profiles[awsApplyProfile] = profile.Profile{ServiceAccount: awsApplyServiceAccount,
		Capabilities: []profile.Capability{profile.GitHubWrite, profile.GitHubReadOnly, profile.AWSApply}}
	c.Profiles[ansibleApplyProfile] = profile.Profile{ServiceAccount: ansibleApplyServiceAccount,
		Capabilities: []profile.Capability{profile.GitHubWrite, profile.GitHubReadOnly, profile.AnsibleApply}}
	c.Policy.OpsProjects = []string{"hollingsworth"}
	c.Policy.AWSApplyProjects = []string{"hollingsworth"}
	c.Policy.AnsibleApplyProjects = []string{"hollingsworth"}
	c.Policy.OpsLabel, c.Policy.OpsOwner = opsLabel, opsOwner
	return r
}

// opsFresh is task opsTask of project, of mode ops with target, its
// start waiting for a blocker now done (its row queued: queuedRow).
func opsFresh(project int64, target profile.OpsTarget, labels ...string) *event.Task {
	t := fresh(opsTask, project, labels, "claude-opus")
	t.Mode, t.OpsTarget = event.NewTaskOps, string(target)
	t.Relations.BlockedBy = []event.Related{{ID: doneBlockerID, ProjectID: project, Done: true}}
	return t
}

// doneBlockerID is the done task opsFresh's start waited for.
const doneBlockerID = 8

// queuedRow is the ledger of a task whose start waits for its blockers:
// its row queued.
var queuedRow = replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: opsTask, Status: route.StatusQueued}}}

// waitingOpsStart decides the update of task tk whose start waited for
// its blockers (its row queued).
func waitingOpsStart(t *testing.T, r route.Router, tk *event.Task, led replay.Ledger) route.FamilyDecision {
	t.Helper()
	led.Tasks = queuedRow.Tasks
	requeue := synthetic(t, opsTask, tk.ProjectID, map[string]any{"requeue": "k", "depth": 1})
	return r.DecideAuthenticated(requeue, route.State{Task: tk}, led).Families[0]
}

// webCmd is the web app's stored command c (on task opsTask unless it
// names another or is a create-task): its header and a web key.
func webCmd(t *testing.T, c event.Command) event.Delivery {
	t.Helper()
	if c.Key == "" {
		c.Key = event.WebKeyPrefix + cmdKey
	}
	if c.Task == 0 && c.Name != event.CommandCreateTask {
		c.Task = opsTask
	}
	return commandRow(t, c, map[string]string{event.WebCommandHeader: string(c.Name)})
}

// commandRow is the stored command c under headers.
func commandRow(t *testing.T, c event.Command, headers map[string]string) event.Delivery {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return event.Delivery{Source: event.SourceCommand, Headers: headers, Body: raw}
}

// decideWebStart decides the owner's web start of tk, its blockers
// dropped.
func decideWebStart(t *testing.T, tk *event.Task) route.FamilyDecision {
	t.Helper()
	tk.Relations.BlockedBy = nil
	d := opsRouter().DecideAuthenticated(webCmd(t, event.Command{Name: event.CommandStart}), route.State{Task: tk},
		replay.Ledger{})
	return family(t, d)
}

// TestEachTargetRoutesToItsOwnProfile: a start of an ops task runs its
// target's run, with its target's profile, ServiceAccount, mode and run
// name, and no other target's capability; a waiting start does the
// same.
func TestEachTargetRoutesToItsOwnProfile(t *testing.T) {
	cases := []struct {
		target  profile.OpsTarget
		name    string
		mode    profile.Mode
		profile string
		account string
		grant   profile.Capability
	}{
		{profile.TargetCluster, "grdn-5-hollingsworth-ops-opus", profile.ModeOps, opsProfile, opsServiceAccount,
			profile.ClusterWrite},
		{profile.TargetAWS, "grdn-5-hollingsworth-aws-apply-opus", profile.ModeAWSApply, awsApplyProfile,
			awsApplyServiceAccount, profile.AWSApply},
		{profile.TargetAnsible, "grdn-5-hollingsworth-ansible-apply-opus", profile.ModeAnsibleApply, ansibleApplyProfile,
			ansibleApplyServiceAccount, profile.AnsibleApply},
	}
	grants := []profile.Capability{profile.ClusterWrite, profile.AWSApply, profile.AnsibleApply}
	for _, c := range cases {
		t.Run(string(c.target), func(t *testing.T) {
			started := decideWebStart(t, opsFresh(hollingsworthID, c.target))
			waited := waitingOpsStart(t, opsRouter(), opsFresh(hollingsworthID, c.target), replay.Ledger{})
			expectFamily(t, started, run.TaskCommand, route.Dispatch, "")
			expectFamily(t, waited, run.TaskImplement, route.Dispatch, "")
			for _, fd := range []route.FamilyDecision{started, waited} {
				if len(fd.Runs) != 1 {
					t.Fatalf("runs %+v", fd.Runs)
				}
				rn := fd.Runs[0]
				if rn.Name != c.name || rn.Branch != "kelos/task-5" || rn.Profile.Mode != c.mode ||
					rn.Profile.Profile != c.profile || rn.Profile.ServiceAccount != c.account ||
					rn.Profile.Workspace != "hollingsworth" {
					t.Fatalf("%s run %+v", c.target, rn)
				}
				for _, g := range grants {
					if slices.Contains(rn.Profile.Capabilities, g) != (g == c.grant) {
						t.Errorf("%s run capabilities %v: %s", c.target, rn.Profile.Capabilities, g)
					}
				}
			}
		})
	}
}

// TestOpsStartIsTheOwners: the owner's start of an ops task (the web
// app's, the /v2/ API's, or a create-task's first message) runs its
// target's run; an ask's start or a chain step's runs nothing.
func TestOpsStartIsTheOwners(t *testing.T) {
	start := func(key string, chain int64) event.Command {
		return event.Command{Key: key, Task: opsTask, Name: event.CommandStart, Chain: chain}
	}
	gordon := map[string]string{event.SyntheticHeader: "s"}
	cases := []struct {
		name    string
		d       func(*testing.T) event.Delivery
		outcome route.Outcome
		reason  string
	}{
		{"web", func(t *testing.T) event.Delivery { return webCmd(t, event.Command{Name: event.CommandStart}) },
			route.Dispatch, ""},
		{"v2 API", func(t *testing.T) event.Delivery { return cmd(t, event.Command{Name: event.CommandStart}) },
			route.Dispatch, ""},
		{"a create-task's first message", func(t *testing.T) event.Delivery {
			return commandRow(t, start(event.NewTaskStartKey, 0), gordon)
		}, route.Dispatch, ""},
		{"an ask's", func(t *testing.T) event.Delivery {
			return commandRow(t, start(event.AskKeyPrefix+"start-1", 0),
				map[string]string{event.AgentCommandHeader: "agent", event.AskCommandHeader: "claude-opus"})
		}, route.Ignore, route.ReasonOpsNotOwner},
		{"a chain step", func(t *testing.T) event.Delivery {
			return commandRow(t, start(event.SyntheticKeyPrefix+"chain-9-5", 9), gordon)
		}, route.Ignore, route.ReasonOpsNotOwner},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tk := opsFresh(hollingsworthID, profile.TargetCluster)
			tk.Relations.BlockedBy = nil
			fd := family(t, opsRouter().DecideAuthenticated(c.d(t), route.State{Task: tk}, replay.Ledger{}))
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			switch {
			case c.reason != "" && (len(fd.Runs) != 0 || len(fd.Actions) != 0):
				t.Fatalf("refused ops start has runs %+v actions %v", fd.Runs, keys(fd.Actions))
			case c.reason == "" && (len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-hollingsworth-ops-opus"):
				t.Fatalf("owner's ops start runs %+v", fd.Runs)
			}
		})
	}
}

// TestOpsStartRefusals: an ops task whose target does not cover its
// project, or names no known target, runs nothing, on a start or a
// waiting start: never its implementation run instead.
func TestOpsStartRefusals(t *testing.T) {
	elsewhere := opsRouter()
	elsewhere.Config.Policy.AWSApplyProjects = []string{"vigie"}
	cases := []struct {
		name   string
		r      route.Router
		tk     func() *event.Task
		reason string
	}{
		{"project uncovered", opsRouter(), func() *event.Task { return opsFresh(vigieID, profile.TargetCluster) },
			route.ReasonOpsNotCovered},
		{"target covers another project", elsewhere,
			func() *event.Task { return opsFresh(hollingsworthID, profile.TargetAWS) }, route.ReasonOpsNotCovered},
		{"target off", router(), func() *event.Task { return opsFresh(hollingsworthID, profile.TargetAnsible) },
			route.ReasonOpsNotCovered},
		{"no target", opsRouter(), func() *event.Task { return opsFresh(hollingsworthID, "") },
			route.ReasonOpsTargetUnknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fd := waitingOpsStart(t, c.r, c.tk(), replay.Ledger{})
			expectFamily(t, fd, run.TaskImplement, route.Ignore, c.reason)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 {
				t.Fatalf("refused ops start has runs %+v actions %v", fd.Runs, keys(fd.Actions))
			}
			tk := c.tk()
			tk.Relations.BlockedBy = nil
			d := c.r.DecideAuthenticated(webCmd(t, event.Command{Name: event.CommandStart}), route.State{Task: tk},
				replay.Ledger{})
			expectFamily(t, family(t, d), run.TaskCommand, route.Ignore, c.reason)
		})
	}
}

// TestOldLabelNoLongerSelectsAMode: a do task its owner created carrying
// a retired label mode's label runs its implementation run.
func TestOldLabelNoLongerSelectsAMode(t *testing.T) {
	r := opsRouter()
	r.Config.Policy.AWSApplyLabel, r.Config.Policy.AWSApplyOwner = "aws-apply", opsOwner
	r.Config.Policy.AnsibleApplyLabel, r.Config.Policy.AnsibleApplyOwner = "ansible-apply", opsOwner
	for _, label := range []string{opsLabel, "aws-apply", "ansible-apply"} {
		t.Run(label, func(t *testing.T) {
			tk := waitingStart(fresh(opsTask, hollingsworthID, []string{label}, "claude-opus"))
			tk.Mode, tk.CreatedBy = event.NewTaskDo, opsOwner
			fd := waitingOpsStart(t, r, tk, replay.Ledger{})
			expectFamily(t, fd, run.TaskImplement, route.Dispatch, "")
			if len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-hollingsworth-impl-opus" ||
				fd.Runs[0].Profile.Mode != profile.ModeImplement {
				t.Fatalf("labelled do task runs %+v", fd.Runs)
			}
		})
	}
}

// TestOpsStartPrecedence: the discuss label is inert on an ops task, and
// a chain parent starts no ops run.
func TestOpsStartPrecedence(t *testing.T) {
	fd := waitingOpsStart(t, opsRouter(), opsFresh(hollingsworthID, profile.TargetCluster, "discuss"), replay.Ledger{})
	expectFamily(t, fd, run.TaskImplement, route.Dispatch, "")
	if len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-hollingsworth-ops-opus" {
		t.Fatalf("ops task with the discuss label runs %+v", fd.Runs)
	}
	fd = waitingOpsStart(t, opsRouter(), opsFresh(hollingsworthID, profile.TargetCluster, "chain"), replay.Ledger{})
	expectFamily(t, fd, run.TaskImplement, route.Ignore, route.ReasonChain)
}

// TestBlockedOpsStartWaits: the owner's start of a blocked ops task waits
// in Gordon, as an implementation run does; once its blockers are done,
// the waiting start runs the ops run.
func TestBlockedOpsStartWaits(t *testing.T) {
	blocked := func() *event.Task {
		tk := opsFresh(hollingsworthID, profile.TargetCluster)
		tk.Relations.BlockedBy = []event.Related{{ID: 9, ProjectID: hollingsworthID}}
		return tk
	}
	d := opsRouter().DecideAuthenticated(webCmd(t, event.Command{Name: event.CommandStart}),
		route.State{Task: blocked()}, replay.Ledger{})
	fd := family(t, d)
	expectFamily(t, fd, run.TaskCommand, route.Act, route.ReasonBlocked)
	if len(fd.Runs) != 0 {
		t.Fatalf("blocked ops start runs %+v", fd.Runs)
	}
	fd = waitingOpsStart(t, opsRouter(), blocked(), replay.Ledger{})
	expectFamily(t, fd, run.TaskImplement, route.Ignore, route.ReasonBlocked)
	fd = waitingOpsStart(t, opsRouter(), opsFresh(hollingsworthID, profile.TargetCluster), replay.Ledger{})
	if len(fd.Runs) != 1 || fd.Runs[0].Name != "grdn-5-hollingsworth-ops-opus" {
		t.Fatalf("unblocked ops start runs %+v", fd.Runs)
	}
}

func TestOpsRunDeduplicates(t *testing.T) {
	led := replay.Ledger{Runs: []route.RunRecord{{Name: "grdn-5-hollingsworth-ops-opus", Active: true,
		Exists: true, Family: run.TaskImplement, TaskID: opsTask}}}
	fd := waitingOpsStart(t, opsRouter(), opsFresh(hollingsworthID, profile.TargetCluster), led)
	expectFamily(t, fd, run.TaskImplement, route.Duplicate, route.ReasonRunActive)
}

// TestOpsFollowUpRunsWithTheUsualProfile pins the legacy comment
// spawners' behaviour: a do message on a started ops task is an ordinary
// follow-up, on the task's branch, with the project's profile and no
// cluster write.
func TestOpsFollowUpRunsWithTheUsualProfile(t *testing.T) {
	_, fd := decideDo(t, opsRouter(), messageID, opsFresh(hollingsworthID, profile.TargetCluster),
		replay.Ledger{Tasks: []replay.TaskStatus{{TaskID: opsTask, Status: route.StatusRunning}}})
	expectFamily(t, fd, run.TaskFollowUp, route.Dispatch, "")
	rn := fd.Runs[0]
	if rn.Name != "grdn-5-hollingsworth-followup-msg42" || rn.Branch != "kelos/task-5" || rn.Identity.Ops ||
		rn.Profile.Mode != profile.ModeFollowUp || rn.Profile.Profile != profiletest.ProfileImageBuild ||
		slices.Contains(rn.Profile.Capabilities, profile.ClusterWrite) {
		t.Fatalf("follow-up of an ops task %+v", rn)
	}
}

// TestTaskMode: the mode a start runs in: the ops target's mode of an
// ops task (the discuss label is inert), else implementation.
func TestTaskMode(t *testing.T) {
	r := opsRouter()
	hollingsworth, _ := r.Config.Project(hollingsworthID)
	cases := []struct {
		name string
		tk   event.Task
		want profile.Mode
	}{
		{"do", event.Task{Mode: event.NewTaskDo}, profile.ModeImplement},
		{"do with an old label", event.Task{Mode: event.NewTaskDo, Labels: []string{opsLabel}}, profile.ModeImplement},
		{"the discuss label is inert", event.Task{Mode: event.NewTaskOps, OpsTarget: "cluster", Labels: []string{"discuss"}},
			profile.ModeOps},
		{"the discuss label alone", event.Task{Mode: event.NewTaskDo, Labels: []string{"discuss"}}, profile.ModeImplement},
		{"cluster", event.Task{Mode: event.NewTaskOps, OpsTarget: "cluster"}, profile.ModeOps},
		{"aws", event.Task{Mode: event.NewTaskOps, OpsTarget: "aws"}, profile.ModeAWSApply},
		{"ansible", event.Task{Mode: event.NewTaskOps, OpsTarget: "ansible"}, profile.ModeAnsibleApply},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.tk.ID, c.tk.ProjectID = opsTask, hollingsworthID
			if got := r.TaskMode(hollingsworth, c.tk); got != c.want {
				t.Fatalf("TaskMode = %q, want %q", got, c.want)
			}
		})
	}
}

func kinds(actions []action.Action) []action.Kind {
	out := []action.Kind{}
	for _, a := range actions {
		out = append(out, a.Kind)
	}
	return out
}
