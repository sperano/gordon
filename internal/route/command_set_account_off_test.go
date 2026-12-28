package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestCommandSetAccountDisabled: a set-account naming an account the
// runner lists but the global settings do not offer is rejected
// account-disabled and writes nothing; one the runner does not list stays
// unknown-account, off or not.
func TestCommandSetAccountDisabled(t *testing.T) {
	off := []string{"secondary", "tertiary"}
	for _, c := range []struct {
		name, account, reason string
	}{
		{"off", "secondary", route.ReasonAccountDisabled},
		{"unlisted and off", "tertiary", route.ReasonUnknownAccount},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := route.State{Task: openTask(nil, "claude-opus"), OffAccounts: off}
			d, fd := decideCmd(t, accountsRouter(), setAccount(c.account), st, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Reject, c.reason)
			if len(fd.Actions) != 0 || d.StatusChange != nil {
				t.Errorf("decision %+v writes", d)
			}
		})
	}
}

// TestCommandSetAccountOthersWhileOneIsOff: with an account off, a
// set-account of an account still offered, or of none, acts.
func TestCommandSetAccountOthersWhileOneIsOff(t *testing.T) {
	for _, account := range []string{"primary", ""} {
		st := route.State{Task: openTask(nil, "claude-opus"), OffAccounts: []string{"secondary"}}
		_, fd := decideCmd(t, accountsRouter(), setAccount(account), st, replay.Ledger{})
		expectFamily(t, fd, run.TaskCommand, route.Act, "")
		if want := accountAction(cmdKey, account); !slices.Equal(fd.Actions, want) {
			t.Errorf("%q: actions %+v, want %+v", account, fd.Actions, want)
		}
	}
}

// TestNewTaskAccountDisabled: a create-task naming an account off is
// refused account-disabled, after unknown-account for one the runner
// does not list; one naming another account, or none, is created.
func TestNewTaskAccountDisabled(t *testing.T) {
	r := accountsRouter()
	sillage, _ := r.Config.ProjectNamed("sillage")
	d := route.ProjectDefaults{OffAccounts: []string{"secondary", "tertiary"}}
	cases := []struct {
		name, account, reason string
	}{
		{"off", "secondary", route.ReasonAccountDisabled},
		{"unlisted and off", "tertiary", route.ReasonUnknownAccount},
		{"another account", "primary", ""},
		{"none", "", ""},
	}
	for _, c := range cases {
		_, reason := r.NewTask(sillage, d, event.CommandNewTask{Title: "T", Agent: "claude-opus", Account: c.account})
		if reason != c.reason {
			t.Errorf("%s: reason %q, want %q", c.name, reason, c.reason)
		}
	}
}

// TestDefaultAccountChosenWhileOff: the runner's default account, which
// the account choices offer even when the settings name it off, is
// accepted by a set-account and a create-task all the same.
func TestDefaultAccountChosenWhileOff(t *testing.T) {
	r := accountsRouter()
	off := []string{"primary"}
	st := route.State{Task: openTask(nil, "claude-opus"), OffAccounts: off}
	_, fd := decideCmd(t, r, setAccount("primary"), st, replay.Ledger{})
	expectFamily(t, fd, run.TaskCommand, route.Act, "")
	if want := accountAction(cmdKey, "primary"); !slices.Equal(fd.Actions, want) {
		t.Errorf("set-account actions %+v, want %+v", fd.Actions, want)
	}
	sillage, _ := r.Config.ProjectNamed("sillage")
	d := route.ProjectDefaults{OffAccounts: off}
	if _, reason := r.NewTask(sillage, d, event.CommandNewTask{Title: "T", Agent: "claude-opus", Account: "primary"}); reason != "" {
		t.Errorf("create-task reason %q, want none", reason)
	}
}
