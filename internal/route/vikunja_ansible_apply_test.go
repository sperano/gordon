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

// The ansible-apply mode of values-hollingsworth.yaml (ansibleApply),
// written out.
const (
	ansibleApplyLabel          = "ansible-apply"
	ansibleApplyProfile        = "ansible-apply-operator"
	ansibleApplyServiceAccount = "kelos-ansible-apply"
)

// ansibleApplyRouter is awsApplyRouter() with the ansible-apply mode on
// for hollingsworth too: all three label modes on at once.
func ansibleApplyRouter() route.Router {
	r := awsApplyRouter()
	r.Config.AnsibleApplyProfile = ansibleApplyProfile
	r.Config.Profiles[ansibleApplyProfile] = profile.Profile{ServiceAccount: ansibleApplyServiceAccount,
		Capabilities: []profile.Capability{profile.GitHubWrite, profile.GitHubReadOnly, profile.AnsibleApply}}
	r.Config.Policy.AnsibleApplyLabel, r.Config.Policy.AnsibleApplyOwner = ansibleApplyLabel, opsOwner
	r.Config.Policy.AnsibleApplyProjects = []string{"hollingsworth"}
	return r
}

func TestAnsibleApplyStartDispatchesTheAnsibleApplyRun(t *testing.T) {
	d := ansibleApplyRouter().Decide(startedBy(t, task(opsTask, hollingsworthID, []string{ansibleApplyLabel}, "claude-opus"), opsOwner),
		route.State{Task: createdBy(opsOwner, hollingsworthID, ansibleApplyLabel)}, replay.Ledger{})
	fd := d.Families[0]
	expectFamily(t, fd, run.VikunjaImplement, route.Dispatch, "")
	if len(fd.Runs) != 1 {
		t.Fatalf("runs %+v", fd.Runs)
	}
	rn := fd.Runs[0]
	if rn.Name != "vik-5-hollingsworth-ansible-apply-opus" || rn.Branch != "kelos/vikunja-5" ||
		!rn.Identity.AnsibleApply || rn.Identity.Ops || rn.Identity.AWSApply || rn.Profile.Mode != profile.ModeAnsibleApply ||
		rn.Profile.Profile != ansibleApplyProfile || rn.Profile.ServiceAccount != ansibleApplyServiceAccount ||
		!slices.Contains(rn.Profile.Capabilities, profile.AnsibleApply) {
		t.Fatalf("ansible-apply run %+v", rn)
	}
	plain := router().Decide(startedBy(t, task(opsTask, hollingsworthID, nil, "claude-opus"), opsOwner),
		route.State{Task: createdBy(opsOwner, hollingsworthID)}, replay.Ledger{}).Families[0]
	if got, want := kinds(fd.Actions), kinds(plain.Actions); !slices.Equal(got, want) {
		t.Fatalf("ansible-apply actions %v, implementation's %v", got, want)
	}
}

func TestAnsibleApplyStartNeedsTheOwner(t *testing.T) {
	cases := []struct {
		name, creator, doer, reason string
	}{
		{"agent creator", "claude-opus", opsOwner, route.ReasonAnsibleApplyCreator},
		{"agent doer", opsOwner, "claude-opus", route.ReasonAnsibleApplyDoer},
		{"synthetic, no doer", opsOwner, "", route.ReasonAnsibleApplyDoer},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := ansibleApplyRouter().Decide(startedBy(t, task(opsTask, hollingsworthID, []string{ansibleApplyLabel}, "claude-opus"), c.doer),
				route.State{Task: createdBy(c.creator, hollingsworthID, ansibleApplyLabel)}, replay.Ledger{})
			fd := d.Families[0]
			expectFamily(t, fd, run.VikunjaImplement, route.Ignore, c.reason)
			if len(fd.Runs) != 0 || len(fd.Actions) != 0 {
				t.Fatalf("refused ansible-apply start has runs %+v actions %v", fd.Runs, keys(fd.Actions))
			}
		})
	}
}

// TestAnsibleApplyModePrecedence: discuss wins over ansible-apply; a task
// carrying its label with another label mode's, both covering the
// project, starts nothing, even the owner's; a label whose mode does not
// cover the project is an ordinary label.
func TestAnsibleApplyModePrecedence(t *testing.T) {
	ansibleOnly := ansibleApplyRouter()
	ansibleOnly.Config.Policy.AnsibleApplyProjects = []string{"vigie"}
	cases := []struct {
		name    string
		r       route.Router
		labels  []string
		outcome route.Outcome
		reason  string
		run     string
	}{
		{"discuss wins over ansible-apply", ansibleApplyRouter(), []string{ansibleApplyLabel, "discuss"}, route.Dispatch, "",
			"vik-5-hollingsworth-discuss-opus"},
		{"discuss wins over all three", ansibleApplyRouter(), []string{opsLabel, awsApplyLabel, ansibleApplyLabel, "discuss"},
			route.Dispatch, "", "vik-5-hollingsworth-discuss-opus"},
		{"ops and ansible-apply", ansibleApplyRouter(), []string{opsLabel, ansibleApplyLabel}, route.Ignore, route.ReasonConflictingModes, ""},
		{"aws-apply and ansible-apply", ansibleApplyRouter(), []string{awsApplyLabel, ansibleApplyLabel}, route.Ignore, route.ReasonConflictingModes, ""},
		{"ansible-apply uncovered", ansibleOnly, []string{opsLabel, ansibleApplyLabel}, route.Dispatch, "", "vik-5-hollingsworth-ops-opus"},
		{"ansible-apply off", awsApplyRouter(), []string{ansibleApplyLabel}, route.Dispatch, "", "vik-5-hollingsworth-impl-opus"},
		{"in progress first", ansibleApplyRouter(), []string{opsLabel, ansibleApplyLabel, "in progress"}, route.Ignore, route.ReasonInProgress, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := c.r.Decide(startedBy(t, task(opsTask, hollingsworthID, c.labels, "claude-opus"), opsOwner),
				route.State{Task: createdBy(opsOwner, hollingsworthID, c.labels...)}, replay.Ledger{})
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

// TestBlockedAnsibleApplyStartDispatches: as an ops start, the owner's
// start of a blocked ansible-apply task submits at once.
func TestBlockedAnsibleApplyStartDispatches(t *testing.T) {
	tk := createdBy(opsOwner, hollingsworthID, ansibleApplyLabel)
	tk.Relations.BlockedBy = []event.Related{{ID: 9, ProjectID: hollingsworthID}}
	d := ansibleApplyRouter().Decide(startedBy(t, task(opsTask, hollingsworthID, []string{ansibleApplyLabel}, "claude-opus"), opsOwner),
		route.State{Task: tk}, replay.Ledger{})
	fd := d.Families[0]
	expectFamily(t, fd, run.VikunjaImplement, route.Dispatch, "")
	if len(fd.Runs) != 1 || fd.Runs[0].Name != "vik-5-hollingsworth-ansible-apply-opus" {
		t.Fatalf("blocked ansible-apply start runs %+v", fd.Runs)
	}
}
