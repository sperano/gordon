package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// labelModeStart is the owner's start of task 5 in hollingsworth with
// label, every label mode on.
func labelModeStart(t *testing.T, label string, led replay.Ledger) route.FamilyDecision {
	t.Helper()
	led.Tasks = queuedRow.Tasks
	d := ansibleApplyRouter().DecideAuthenticated(startedBy(t, task(opsTask, hollingsworthID, []string{label}, "claude-opus"), opsOwner),
		route.State{Task: createdBy(opsOwner, hollingsworthID, label)}, led)
	return d.Families[0]
}

// TestTaskRunsLeadWithTheGordonID: every family that starts a run of a
// task names it grdn-<Gordon id>-... and pushes kelos/task-<Gordon id>,
// never its ledger key's.
func TestTaskRunsLeadWithTheGordonID(t *testing.T) {
	wake := event.Command{Key: "gordon-wake-3", Name: event.CommandWake, Wake: 3}
	families := []struct {
		name, rest string
		branched   bool
		decide     func(*testing.T, replay.Ledger) route.FamilyDecision
	}{
		{"implementation", "sillage-impl-opus", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandStart},
				route.State{Task: openTask(nil, "claude-opus")}, led)
			return fd
		}},
		{"discuss", "sillage-discuss-opus", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandStart},
				route.State{Task: openTask([]string{"discuss"}, "claude-opus")}, led)
			return fd
		}},
		{"ops", "hollingsworth-ops-opus", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			return labelModeStart(t, opsLabel, led)
		}},
		{"aws-apply", "hollingsworth-aws-apply-opus", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			return labelModeStart(t, awsApplyLabel, led)
		}},
		{"ansible-apply", "hollingsworth-ansible-apply-opus", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			return labelModeStart(t, ansibleApplyLabel, led)
		}},
		{"follow-up", "sillage-followup-msg42", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			led.Tasks = rowStatus(route.StatusRunning).Tasks
			_, fd := decideDo(t, router(), messageID, fresh(5, 136, nil, "claude-opus"), led)
			return fd
		}},
		{"answer", "sillage-followup-msg42", false, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			_, fd := decideDo(t, router(), messageID, fresh(5, 136, nil, "claude-opus"), led)
			return fd
		}},
		{"wake", "sillage-wake-w3", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			led.Tasks = rowStatus(route.StatusRunning).Tasks
			return router().DecideAuthenticated(gordonCmd(t, wake), wakeState(openTask(nil, "claude-opus")), led).Families[0]
		}},
		{"post-merge step", "sillage-step2-01234567", false, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			st := route.State{Task: fresh(5, 136, nil), Steps: bound(succeeded("s1")), Synced: ptr(true)}
			fd, _ := stepsFamily(t, stepsRouter(), st, led)
			return fd
		}},
	}
	const lead, taskBranch = "grdn-900-", "kelos/task-900"
	for _, f := range families {
		t.Run(f.name, func(t *testing.T) {
			rn := onlyRun(t, f.decide(t, keyedByGordonID(replay.Ledger{})))
			branch := ""
			if f.branched {
				branch = taskBranch
			}
			if rn.Name != lead+f.rest || rn.Branch != branch || rn.Identity.TaskBranch() != taskBranch {
				t.Fatalf("run %s on %q (task branch %q), want %s on %q (task branch %q)", rn.Name, rn.Branch,
					rn.Identity.TaskBranch(), lead+f.rest, branch, taskBranch)
			}
		})
	}
}

// TestPRRunsLeadWithTheGordonID: a follow-up, a review and a conflict run
// on a kelos/task-<id> pull request lead with that Gordon id and push the
// head; on a former kelos/vikunja-<id> branch, which names no task, the
// follow-up and the review lead with notask- and its conflict is ignored
// (no linked task).
func TestPRRunsLeadWithTheGordonID(t *testing.T) {
	cases := []struct {
		name   string
		head   string
		review string
		follow string
		clash  string // "" when the conflict is ignored
	}{
		{"task branch", "kelos/task-5", "grdn-5-vigie-challenger-4-abc12345", "grdn-5-vigie-followup-4-cmt77",
			"grdn-5-vigie-conflict-4-89abcdef-abc12345"},
		{"former Vikunja branch", "kelos/vikunja-5", "notask-vigie-challenger-4-abc12345", "notask-vigie-followup-4-cmt77",
			""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := router()
			pr := func() *event.PullRequest {
				p := openPR()
				p.HeadRef = c.head
				return p
			}
			d := r.Decide(prEvent(t, prOpts{action: "opened", author: "sperano", head: c.head}),
				withLinked(route.State{PullRequest: pr()}), replay.Ledger{})
			if review := d.Families[0]; len(review.Runs) == 0 || review.Runs[0].Name != c.review || review.Runs[0].Branch != "" {
				t.Errorf("review %s %s %+v, want %s", review.Outcome, review.Reason, review.Runs, c.review)
			}
			fd := family(t, r.Decide(ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon\nplease", true)),
				withLinked(route.State{PullRequest: pr()}), replay.Ledger{}))
			if rn := onlyRun(t, fd); rn.Name != c.follow || rn.Branch != c.head {
				t.Errorf("follow-up %s on %s, want %s on %s", rn.Name, rn.Branch, c.follow, c.head)
			}
			conflicted := conflictedPR()
			conflicted.HeadRef = c.head
			fd = family(t, r.DecideAuthenticated(conflictEventOn(t, "vigie", c.head, false),
				withLinked(route.State{PullRequest: conflicted}), replay.Ledger{}))
			if c.clash == "" {
				expectFamily(t, fd, run.PRConflict, route.Ignore, route.ReasonNoLinkedTask)
			} else if rn := onlyRun(t, fd); rn.Name != c.clash || rn.Branch != c.head {
				t.Errorf("conflict %s on %s, want %s on %s", rn.Name, rn.Branch, c.clash, c.head)
			}
		})
	}
}
