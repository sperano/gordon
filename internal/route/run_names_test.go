package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// taskKeyCase is how task 5's runs are keyed in a run-name test: the
// ledger keying them, the lead their names take and the agent branch
// their branch-pushing runs take.
type taskKeyCase struct {
	name   string
	keyed  func(replay.Ledger) replay.Ledger
	lead   string
	branch string
}

// taskKeyCases are a task created since its runs are keyed by its Gordon
// id and a legacy one, whose runs pushed kelos/vikunja-5: both lead with
// grdn-<Gordon id>.
var taskKeyCases = []taskKeyCase{
	{"new task", keyedByGordonID, "grdn-900-", "kelos/task-900"},
	{"legacy task", legacyKeyed, "grdn-7-", "kelos/vikunja-5"},
}

// labelModeStart is the owner's start of task 5 in hollingsworth with
// label, every label mode on.
func labelModeStart(t *testing.T, label string, led replay.Ledger) route.FamilyDecision {
	t.Helper()
	d := ansibleApplyRouter().Decide(startedBy(t, task(opsTask, hollingsworthID, []string{label}, "claude-opus"), opsOwner),
		route.State{Task: createdBy(opsOwner, hollingsworthID, label)}, led)
	return d.Families[0]
}

// TestTaskRunsLeadWithTheGordonID: every family that starts a run of a
// task names it grdn-<Gordon id>-..., whether the task is new or its runs
// keep its kelos/vikunja-<id> branch, and the run pushes that branch.
func TestTaskRunsLeadWithTheGordonID(t *testing.T) {
	wake := event.Command{Key: "gordon-wake-3", Name: event.CommandWake, Wake: 3}
	families := []struct {
		name, rest string
		branched   bool
		decide     func(*testing.T, replay.Ledger) route.FamilyDecision
	}{
		{"implementation", "sillage-impl-opus", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandStart},
				route.State{Task: inBucket("To-Do", nil, "claude-opus")}, led)
			return fd
		}},
		{"discuss", "sillage-discuss-opus", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandStart},
				route.State{Task: inBucket("To-Do", []string{"discuss"}, "claude-opus")}, led)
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
		{"follow-up", "sillage-followup-cmt9", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			led.Tasks = rowStatus(route.StatusRunning).Tasks
			return family(t, implicitRouter().Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, implicitText, "eric"),
				route.State{Task: fresh(5, 136, nil, "claude-opus")}, led))
		}},
		{"answer", "sillage-followup-cmt9", false, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			return family(t, implicitRouter().Decide(comment(t, task(5, 136, nil, "claude-opus"), 9, implicitText, "eric"),
				route.State{Task: fresh(5, 136, nil, "claude-opus")}, led))
		}},
		{"wake", "sillage-wake-w3", true, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			led.Tasks = rowStatus(route.StatusRunning).Tasks
			return router().DecideAuthenticated(gordonCmd(t, wake), wakeState(inBucket("Doing", nil, "claude-opus")), led).Families[0]
		}},
		{"post-merge step", "sillage-step2-01234567", false, func(t *testing.T, led replay.Ledger) route.FamilyDecision {
			st := route.State{Task: fresh(5, 136, nil), Steps: bound(succeeded("s1")), Synced: ptr(true)}
			fd, _ := stepsFamily(t, stepsRouter(), st, led)
			return fd
		}},
	}
	for _, k := range taskKeyCases {
		for _, f := range families {
			t.Run(k.name+"/"+f.name, func(t *testing.T) {
				rn := onlyRun(t, f.decide(t, k.keyed(replay.Ledger{})))
				branch := ""
				if f.branched {
					branch = k.branch
				}
				if rn.Name != k.lead+f.rest || rn.Branch != branch || rn.Identity.TaskBranch() != k.branch {
					t.Fatalf("run %s on %q (task branch %q), want %s on %q (task branch %q)", rn.Name, rn.Branch,
						rn.Identity.TaskBranch(), k.lead+f.rest, branch, k.branch)
				}
			})
		}
	}
}

// TestPRRunsLeadWithTheGordonID: a follow-up, a review and a conflict run
// on a legacy task's kelos/vikunja-5 pull request lead with its row's
// Gordon id and push the head; with no row they lead with notask-.
func TestPRRunsLeadWithTheGordonID(t *testing.T) {
	cases := []struct {
		name   string
		linked int64
		review string
		follow string
		clash  string
	}{
		{"row", legacyGordonTask, "grdn-7-vigie-challenger-4-abc12345", "grdn-7-vigie-followup-4-cmt77",
			"grdn-7-vigie-conflict-4-89abcdef-abc12345"},
		{"no row", 0, "notask-vigie-challenger-4-abc12345", "notask-vigie-followup-4-cmt77",
			"notask-f58dee80-conflict-4-89abcdef-abc12345"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := router()
			linked := func(st route.State) route.State {
				st = withLinked(st)
				st.PRTask.GordonID = c.linked
				return st
			}
			d := r.Decide(prEvent(t, prOpts{action: "opened", author: "sperano", head: "kelos/vikunja-5"}),
				linked(route.State{PullRequest: openPR()}), replay.Ledger{})
			if review := d.Families[0]; len(review.Runs) == 0 || review.Runs[0].Name != c.review || review.Runs[0].Branch != "" {
				t.Errorf("review %s %s %+v, want %s", review.Outcome, review.Reason, review.Runs, c.review)
			}
			fd := family(t, r.Decide(ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon\nplease", true)),
				linked(route.State{PullRequest: openPR()}), replay.Ledger{}))
			if rn := onlyRun(t, fd); rn.Name != c.follow || rn.Branch != "kelos/vikunja-5" {
				t.Errorf("follow-up %s on %s, want %s on kelos/vikunja-5", rn.Name, rn.Branch, c.follow)
			}
			st := conflictState(conflictedPR(), "claude-opus")
			st.PRTask.GordonID = c.linked
			fd = family(t, r.DecideAuthenticated(conflictEvent(t, "vigie", false), st, replay.Ledger{}))
			if rn := onlyRun(t, fd); rn.Name != c.clash || rn.Branch != "kelos/vikunja-5" {
				t.Errorf("conflict %s on %s, want %s on kelos/vikunja-5", rn.Name, rn.Branch, c.clash)
			}
		})
	}
}

// TestRunsUnderFormerNamesAreDuplicates: a run a legacy task's request
// already started under its former vik- name (or task- name) is the same
// run: the start is a duplicate, and a PR follow-up's replayed draft names
// the run that exists.
func TestRunsUnderFormerNamesAreDuplicates(t *testing.T) {
	for _, former := range []string{"vik-5-sillage-impl-opus", "task-7-sillage-impl-opus"} {
		t.Run(former, func(t *testing.T) {
			led := legacyKeyed(replay.Ledger{Runs: []route.RunRecord{{Name: former, Active: true}}})
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandStart},
				route.State{Task: inBucket("To-Do", nil, "claude-opus")}, led)
			expectFamily(t, fd, run.TaskCommand, route.Duplicate, route.ReasonRunActive)
		})
	}
	const former = "vik-5-vigie-followup-4-cmt77"
	fd := family(t, router().Decide(ghDelivery(t, "issue_comment", issueComment("created", "sperano", "/gordon\nplease", true)),
		linkedState(openPR()), replay.Ledger{Runs: []route.RunRecord{{Name: former, Active: true}}}))
	expectFamily(t, fd, run.PRFollowUp, route.Act, route.ReasonRunActive)
	i := slices.IndexFunc(fd.Actions, func(a action.Action) bool { return a.Kind == action.ConvertDraft })
	if len(fd.Runs) != 0 || i < 0 || fd.Actions[i].Detail != former {
		t.Fatalf("runs %+v actions %+v, want the draft replayed for %s", fd.Runs, fd.Actions, former)
	}
}
