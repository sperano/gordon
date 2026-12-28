package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// The efforts of the effort tests: claude-opus's own, one its runner
// (claude-code) also takes, and one it does not.
const (
	variantEffort     = "medium"
	rowEffort         = "max"
	unsupportedEffort = "turbo"
)

// effortCase is one implementation run kind, decided with its task row
// (or its pull request's linked task row) naming effort.
type effortCase struct {
	name   string
	family run.Family
	decide func(t *testing.T, effort string) route.Decision
}

// rowTask is task 5, assigned claude-opus, its row naming effort.
func rowTask(effort string) *event.Task {
	tk := openTask(nil, "claude-opus")
	tk.Effort = effort
	return tk
}

// linkedEffort is st with its pull request linked to task 5, whose row
// names claude-opus and effort.
func linkedEffort(st route.State, effort string) route.State {
	st.PRTask = &route.PRTask{Ref: run.GordonRef(5), Row: true, Agent: "claude-opus", Effort: effort}
	return st
}

// effortCases are every implementation run kind: a start, a waiting
// start its blockers' end starts, a task follow-up, a wake, a pull
// request follow-up, a conflict run and a speculative resolution.
func effortCases() []effortCase {
	return []effortCase{
		{"start", run.TaskCommand, func(t *testing.T, effort string) route.Decision {
			return router().DecideAuthenticated(cmd(t, event.Command{Name: event.CommandStart}),
				route.State{Task: rowTask(effort)}, replay.Ledger{})
		}},
		{"waiting start", run.TaskImplement, func(t *testing.T, effort string) route.Decision {
			return router().DecideAuthenticated(updated(t, task(5, 136, nil, "claude-opus")),
				route.State{Task: waitingStart(rowTask(effort))}, rowStatus(route.StatusQueued))
		}},
		{"follow-up", run.TaskFollowUp, func(t *testing.T, effort string) route.Decision {
			d := cmd(t, event.Command{Name: event.CommandDo, Text: "also cover the README"})
			d.InboxID = messageID
			return router().DecideAuthenticated(d, route.State{Task: rowTask(effort)}, rowStatus(route.StatusRunning))
		}},
		{"wake", run.TaskWake, func(t *testing.T, effort string) route.Decision {
			wake := event.Command{Key: "gordon-wake-3", Name: event.CommandWake, Wake: 3}
			return router().DecideAuthenticated(gordonCmd(t, wake), wakeState(rowTask(effort)),
				rowStatus(route.StatusRunning))
		}},
		{"pull request follow-up", run.PRFollowUp, func(t *testing.T, effort string) route.Decision {
			d := ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon go on", true))
			return router().Decide(d, linkedEffort(route.State{PullRequest: openPR()}, effort), replay.Ledger{})
		}},
		{"conflict", run.PRConflict, func(t *testing.T, effort string) route.Decision {
			return router().DecideAuthenticated(conflictEvent(t, "vigie", false),
				linkedEffort(route.State{PullRequest: conflictedPR()}, effort), replay.Ledger{})
		}},
		{"speculative resolution", run.PRConflict, func(t *testing.T, effort string) route.Decision {
			return resolving().DecideAuthenticated(resolveEvent(t, false),
				linkedEffort(route.State{PullRequest: openPR()}, effort), replay.Ledger{})
		}},
	}
}

// runFamily is dec's family f.
func runFamily(t *testing.T, dec route.Decision, f run.Family) route.FamilyDecision {
	t.Helper()
	for _, fd := range dec.Families {
		if fd.Family == f {
			return fd
		}
	}
	t.Fatalf("no %s family in %+v", f, dec)
	return route.FamilyDecision{}
}

// TestRunsTakeTheRowEffort: every implementation run takes its task
// row's effort when the row names one, else its variant's.
func TestRunsTakeTheRowEffort(t *testing.T) {
	for _, c := range effortCases() {
		for _, e := range []struct{ row, want string }{{rowEffort, rowEffort}, {"", variantEffort}} {
			t.Run(c.name+"/row "+e.row, func(t *testing.T) {
				fd := runFamily(t, c.decide(t, e.row), c.family)
				expectFamily(t, fd, c.family, route.Dispatch, "")
				if len(fd.Runs) != 1 || fd.Runs[0].Profile.Effort != e.want {
					t.Fatalf("runs %+v, want one of effort %q", fd.Runs, e.want)
				}
			})
		}
	}
}

// TestUnsupportedRowEffortRefusesTheRun: a row effort its agent's runner
// no longer takes refuses the run, rather than falling back on the
// variant's effort.
func TestUnsupportedRowEffortRefusesTheRun(t *testing.T) {
	for _, c := range effortCases() {
		t.Run(c.name, func(t *testing.T) {
			fd := runFamily(t, c.decide(t, unsupportedEffort), c.family)
			expectFamily(t, fd, c.family, route.Reject, profile.CodeUnsupportedEffort)
			if len(fd.Runs) != 0 {
				t.Fatalf("runs %+v, want none", fd.Runs)
			}
		})
	}
}
