package store_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// planTask is the task the plan tests plan: subtaskParent, so the
// subtask helpers' batch keys name it.
const planTask = subtaskParent

// planAuthor is the ask agent the plan tests propose as.
const planAuthor = "claude-opus"

// taskRevision is a one-task revision titled title, choosing cores-8.
func taskRevision(title string) route.PlanRevision {
	return route.PlanRevision{Title: title, Brief: "Brief of " + title, Outcome: "Italian UI", Scope: "web",
		Exclusions: []string{"CLI"}, Acceptance: []string{"locale persists"}, Assumptions: []string{"English fallback"},
		Questions: []string{}, Shape: route.PlanShapeTask, Task: route.PlanChoices{Cores: "cores-8"},
		Rationale: "one PR"}
}

// childRevision is a children revision of n children, each blocked by
// the one before it.
func childRevision(n int) route.PlanRevision {
	rev := route.PlanRevision{Title: "Split", Brief: "In parts.", Shape: route.PlanShapeChildren}
	for i := range n {
		c := route.PlanChild{Title: "Part " + string(rune('A'+i)), Brief: "b", BlockedBy: []int{}}
		if i > 0 {
			c.BlockedBy = []int{i - 1}
		}
		rev.Children = append(rev.Children, c)
	}
	return rev
}

// propose proposes rev on task and returns its number.
func propose(t *testing.T, s *store.Store, task int64, rev route.PlanRevision) int {
	t.Helper()
	n, err := s.ProposePlan(ctx, task, rev, planAuthor, "")
	if err != nil {
		t.Fatalf("ProposePlan: %v", err)
	}
	return n
}

// approvalDecision is the approve-plan decision of revision of
// planTask under command key, with an apply-plan action.
func approvalDecision(key string, revision int, resolved route.PlanResolved) route.Decision {
	a := action.New(action.ApplyPlan, action.Task(planTask), string(rune('0'+revision)))
	a.Detail = `{"title":"T","description":"B"}`
	return route.Decision{Outcome: route.Act, DeliveryKey: "command/task/40/" + key,
		Plan:     &route.PlanApproval{Task: planTask, Revision: revision, By: "command/task/40/" + key, Resolved: resolved},
		Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Act, Actions: []action.Action{a}}}}
}

// actionCount is how many actions of kind the outbox holds.
func actionCount(t *testing.T, dbURL string, kind action.Kind) int {
	t.Helper()
	var n int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM actions WHERE kind = $1`, []any{string(kind)}, &n)
	return n
}

// TestProposePlanNumbersRevisions: each proposal is the next revision of
// its task's plan, from 1, kept as proposed; the plan reads them oldest
// first, and a plan command's read the head and the revision it names.
func TestProposePlanNumbersRevisions(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, planTask, route.StatusWaitingOnYou, 0)
	seedSchedTask(t, dbURL, planTask+1, route.StatusBacklog, 0)
	first, second := taskRevision("First"), childRevision(2)
	if got := []int{propose(t, s, planTask, first), propose(t, s, planTask, second),
		propose(t, s, planTask+1, first)}; !slices.Equal(got, []int{1, 2, 1}) {
		t.Fatalf("revisions %v, want 1 and 2 on the task, 1 on the other", got)
	}
	plan, err := s.PlanOf(ctx, planTask)
	if err != nil || len(plan.Revisions) != 2 || plan.Approval != nil {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	first.Revision, second.Revision, first.Children = 1, 2, []route.PlanChild{}
	if got := plan.Revisions[0]; !reflect.DeepEqual(got.PlanRevision, first) || got.Author != planAuthor ||
		got.CreatedAt.IsZero() {
		t.Errorf("first revision %+v, want %+v by %s", got, first, planAuthor)
	}
	second.Exclusions, second.Acceptance, second.Assumptions, second.Questions = []string{}, []string{}, []string{}, []string{}
	if got := plan.Latest(); !reflect.DeepEqual(got.PlanRevision, second) {
		t.Errorf("latest %+v, want %+v", got.PlanRevision, second)
	}
	st, err := s.PlanStateOf(ctx, planTask, 1)
	if err != nil || st.Latest != 2 || st.Approved != 0 || st.Revision == nil || !reflect.DeepEqual(*st.Revision, first) {
		t.Errorf("plan state %+v, %v; want latest 2 with revision 1", st, err)
	}
	if st, err := s.PlanStateOf(ctx, planTask, 3); err != nil || st.Latest != 2 || st.Revision != nil {
		t.Errorf("plan state of a revision never proposed %+v, %v", st, err)
	}
	if st, err := s.PlanStateOf(ctx, planTask+2, 1); err != nil || !reflect.DeepEqual(st, route.PlanState{}) {
		t.Errorf("plan state of a task without a plan %+v, %v", st, err)
	}
}

// TestPlanRevisionsAreImmutable: a revision once written is neither
// changed nor deleted, even by the schema's owner.
func TestPlanRevisionsAreImmutable(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, planTask, route.StatusBacklog, 0)
	propose(t, s, planTask, taskRevision("First"))
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{`UPDATE plan_revisions SET title = 'Other'`, `DELETE FROM plan_revisions`} {
		if _, err := conn.Exec(ctx, q); err == nil || !strings.Contains(err.Error(), "plan revision 1 of task 40 is immutable") {
			t.Errorf("%s: %v, want it refused", q, err)
		}
	}
	plan, err := s.PlanOf(ctx, planTask)
	if err != nil || len(plan.Revisions) != 1 || plan.Revisions[0].Title != "First" {
		t.Errorf("plan %+v, %v; want revision 1 as proposed", plan, err)
	}
}

// TestProposePlanRefusals: no plan for a task missing, archived, closed
// or not a do task, after the approval, or past the revision cap.
func TestProposePlanRefusals(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, 41, route.StatusBacklog, 0)
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = 41`)
	seedSchedTask(t, dbURL, 42, route.StatusDone, 0)
	seedSchedTask(t, dbURL, 43, route.StatusWontDo, 0)
	seedSchedTask(t, dbURL, 44, route.StatusBacklog, 0)
	storetest.Exec(t, dbURL, `UPDATE tasks SET mode = 'ask' WHERE id = 44`)
	seedSchedTask(t, dbURL, 45, route.StatusBacklog, 0)
	for range store.MaxPlanRevisionsPerTask {
		propose(t, s, 45, taskRevision("Again"))
	}
	seedSchedTask(t, dbURL, planTask, route.StatusWaitingOnYou, 0)
	propose(t, s, planTask, taskRevision("First"))
	complete(t, s, "k1", approvalDecision("k1", 1, route.PlanResolved{Task: &route.PlanChoices{Agent: "claude-opus"}}))
	for _, c := range []struct {
		task int64
		want error
	}{
		{99, store.ErrNoTask},
		{41, store.ErrTaskArchived},
		{42, store.ErrPlanTaskClosed},
		{43, store.ErrPlanTaskClosed},
		{44, store.ErrNotDoTask},
		{45, store.ErrPlanLimit},
		{planTask, store.ErrPlanApproved},
	} {
		if n, err := s.ProposePlan(ctx, c.task, taskRevision("No"), planAuthor, ""); !errors.Is(err, c.want) || n != 0 {
			t.Errorf("task %d: %d, %v; want %v", c.task, n, err, c.want)
		}
	}
	if plan, err := s.PlanOf(ctx, 45); err != nil || len(plan.Revisions) != store.MaxPlanRevisionsPerTask {
		t.Errorf("task 45 has %d revisions, %v; want the cap", len(plan.Revisions), err)
	}
}

// TestPlanApprovalRecordedOnce: an approval of the latest revision is
// recorded with its resolved choices and its actions; a second approval
// of it, under another key, is a duplicate that writes nothing, and an
// approval of a revision a newer one replaced is stale, its actions
// dropped.
func TestPlanApprovalRecordedOnce(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, planTask, route.StatusWaitingOnYou, 0)
	propose(t, s, planTask, taskRevision("First"))
	stale := approvalDecision("k0", 1, route.PlanResolved{})
	propose(t, s, planTask, taskRevision("Second"))
	got := complete(t, s, "k0", stale)
	if got.Outcome != route.Stale || got.Reason != route.ReasonPlanChanged || got.Plan != nil ||
		actionCount(t, dbURL, action.ApplyPlan) != 0 {
		t.Fatalf("stale approval %+v with %d actions, want plan-changed and none", got, actionCount(t, dbURL, action.ApplyPlan))
	}
	resolved := route.PlanResolved{Task: &route.PlanChoices{Agent: "claude-opus", Effort: "high", Cores: "cores-8"}}
	if got := complete(t, s, "k1", approvalDecision("k1", 2, resolved)); got.Outcome != route.Act {
		t.Fatalf("approval %+v, want act", got)
	}
	plan, err := s.PlanOf(ctx, planTask)
	if err != nil || plan.Approval == nil || plan.Approval.Revision != 2 || plan.Approval.By != "command/task/40/k1" ||
		!reflect.DeepEqual(plan.Approval.Resolved, resolved) || plan.Approval.Applied || plan.Approval.ApprovedAt.IsZero() {
		t.Fatalf("approval %+v, %v; want revision 2 with %+v, not applied", plan.Approval, err, resolved)
	}
	again := complete(t, s, "k2", approvalDecision("k2", 2, route.PlanResolved{}))
	if again.Outcome != route.Duplicate || again.Reason != route.ReasonPlanApproved || again.Plan != nil {
		t.Errorf("second approval %+v, want plan-approved", again)
	}
	if n := actionCount(t, dbURL, action.ApplyPlan); n != 1 {
		t.Errorf("%d apply-plan actions, want the first approval's alone", n)
	}
	if st, err := s.PlanStateOf(ctx, planTask, 2); err != nil || st.Approved != 2 || st.Latest != 2 {
		t.Errorf("plan state %+v, %v; want revision 2 approved", st, err)
	}
}

// TestApplyPlanOneTask: applying a one-task plan keeps the task's idea,
// adopts the revision's title and brief (an edit the transcript records
// as the owner's), writes the resolved choices to the row and queues
// Gordon's own start, once; a revision not approved fails.
func TestApplyPlanOneTask(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, planTask, route.StatusBacklog, 0)
	storetest.Exec(t, dbURL, `UPDATE tasks SET title = 'translate it', description = '<p>to Italian</p>',
		description_format = 'html', agent = 'gpt-sol' WHERE id = $1`, planTask)
	propose(t, s, planTask, taskRevision("Add Italian"))
	if _, err := s.ApplyPlan(ctx, planTask, 1, route.PlanApply{Title: "X"}, "eric"); !errors.Is(err, store.ErrNoPlanApproval) {
		t.Fatalf("apply before the approval: %v, want ErrNoPlanApproval", err)
	}
	complete(t, s, "k1", approvalDecision("k1", 1, route.PlanResolved{Task: &route.PlanChoices{}}))
	choices := route.PlanChoices{Agent: "claude-sonnet", Effort: "high", Cores: "cores-8", Memory: "16Gi"}
	apply := route.PlanApply{Title: "Add Italian", Description: "Translate **it**.", Choices: &choices, Start: true}
	for i, want := range []bool{true, false} {
		if applied, err := s.ApplyPlan(ctx, planTask, 1, apply, "eric"); err != nil || applied != want {
			t.Fatalf("apply %d = %v, %v; want %v", i, applied, err, want)
		}
	}
	var title, desc, format, agent, effort, cores, memory, by string
	storetest.QueryRow(t, dbURL, `SELECT title, description, description_format, agent, effort, cores, memory,
		description_edited_by FROM tasks WHERE id = $1`, []any{planTask},
		&title, &desc, &format, &agent, &effort, &cores, &memory, &by)
	if got := []string{title, desc, format, agent, effort, cores, memory, by}; !slices.Equal(got,
		[]string{"Add Italian", "Translate **it**.", "markdown", "claude-sonnet", "high", "cores-8", "16Gi", "eric"}) {
		t.Errorf("row %v", got)
	}
	plan, err := s.PlanOf(ctx, planTask)
	want := store.OriginalIdea{Title: "translate it", Description: store.TaskDescription{Text: "<p>to Italian</p>",
		Format: store.FormatHTML, Set: true}}
	if err != nil || !plan.Approval.Applied || !reflect.DeepEqual(plan.Approval.Original, want) {
		t.Errorf("approval %+v, %v; want applied keeping %+v", plan.Approval, err, want)
	}
	var starts int
	var header string
	storetest.QueryRow(t, dbURL, `SELECT count(*), max(headers ->> $2) FROM inbox WHERE delivery_key = $1`,
		[]any{"command/task/40/" + route.PlanStartKey, store.SyntheticHeader}, &starts, &header)
	if starts != 1 || header != store.SyntheticStart {
		t.Errorf("%d start commands (header %q), want Gordon's own one", starts, header)
	}
	var edits int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE task_key = $1 AND detail = $2
		AND author = 'eric' AND body = 'Translate **it**.'`, []any{planTask, store.DescriptionEditDetail}, &edits)
	if edits != 1 {
		t.Errorf("%d description edits recorded, want 1", edits)
	}
	if applied, err := s.PlanApplied(ctx, planTask, 1); !applied || err != nil {
		t.Errorf("PlanApplied = %v, %v; want true", applied, err)
	}
	if applied, err := s.PlanApplied(ctx, planTask, 2); applied || err != nil {
		t.Errorf("PlanApplied of a revision never approved = %v, %v; want false", applied, err)
	}
}

// TestApplyPlanChildrenAdoptsOnly: a children plan's apply adopts the
// title and brief alone: the parent's agent and choices stay, and no
// start of it is queued.
func TestApplyPlanChildrenAdoptsOnly(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, planTask, route.StatusBacklog, 0)
	storetest.Exec(t, dbURL, `UPDATE tasks SET agent = 'gpt-sol', effort = 'low', cores = 'cores-2' WHERE id = $1`, planTask)
	propose(t, s, planTask, childRevision(2))
	complete(t, s, "k1", approvalDecision("k1", 1, route.PlanResolved{Children: []route.PlanChoices{{}, {}}}))
	if applied, err := s.ApplyPlan(ctx, planTask, 1, route.PlanApply{Title: "Split", Description: "In parts."}, "eric"); err != nil ||
		!applied {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	var title, agent, effort, cores string
	var memory *string
	storetest.QueryRow(t, dbURL, `SELECT title, agent, effort, cores, memory FROM tasks WHERE id = $1`, []any{planTask},
		&title, &agent, &effort, &cores, &memory)
	if title != "Split" || agent != "gpt-sol" || effort != "low" || cores != "cores-2" || memory != nil {
		t.Errorf("row %s %s %s %s %v: want the title alone changed", title, agent, effort, cores, memory)
	}
	var starts int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM inbox WHERE delivery_key = $1`,
		[]any{"command/task/40/" + route.PlanStartKey}, &starts)
	if starts != 0 {
		t.Errorf("%d start commands, want none: the parent gets no run", starts)
	}
}

// childrenApproval is the approval of planTask's revision 1, a children
// plan of n, with its approved proposals and their create-task actions,
// each after the one before it, as the router decides it.
func childrenApproval(key string, n int) route.Decision {
	dec := approvalDecision(key, 1, route.PlanResolved{Children: make([]route.PlanChoices, n)})
	batch := route.PlanBatch(planTask)
	w := &route.SubtaskWrites{Parent: planTask, Batch: batch}
	var prev action.Action
	for i := range n {
		p := route.NewProposal{Key: route.SubtaskKey(batch, i), Position: i, Title: "Part", Mode: "do", State: approved}
		a := action.New(action.CreateTask, action.TaskProject(136), p.Key)
		if i > 0 {
			p.BlockedBy, a = []string{route.SubtaskKey(batch, i-1)}, a.WaitFor(prev)
		}
		w.Proposals = append(w.Proposals, p)
		dec.Families[0].Actions = append(dec.Families[0].Actions, a)
		prev = a
	}
	dec.Subtasks = w
	return dec
}

// TestPlanChildrenPartialCreation: a children plan whose second create
// fails keeps the first child, records the failure on the second and
// the third (cancelled behind it), and keeps the approval; approving it
// again creates nothing more.
func TestPlanChildrenPartialCreation(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, planTask, route.StatusWaitingOnYou, 0)
	propose(t, s, planTask, childRevision(3))
	complete(t, s, "k1", childrenApproval("k1", 3))
	if cs, err := s.ClaimActions(ctx, "w", 1, testTTL); err != nil || len(cs) != 1 || cs[0].Action.Kind != action.ApplyPlan {
		t.Fatalf("claimed %+v, %v; want the apply-plan first", cs, err)
	} else if err := s.ActionDone(ctx, cs[0].Lease); err != nil {
		t.Fatal(err)
	}
	first := claimCreate(t, s)
	link(t, s, dbURL, "plan", 0, route.StatusBacklog)
	if err := s.ActionDone(ctx, first.Lease); err != nil {
		t.Fatal(err)
	}
	if err := s.ActionFailed(ctx, claimCreate(t, s).Lease, "store answered 500"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.CancelOrphans(ctx); err != nil || n != 1 {
		t.Fatalf("CancelOrphans = %d, %v; want the third create", n, err)
	}
	have, err := s.AgentSubtasksOf(ctx, planTask)
	if err != nil || len(have.Items) != 3 {
		t.Fatalf("subtasks %+v, %v", have, err)
	}
	var got []string
	for _, p := range have.Items {
		got = append(got, p.State+":"+p.Failure)
	}
	if want := []string{"approved:", "failed:store answered 500",
		"failed:an earlier subtask of its batch could not be created"}; !slices.Equal(got, want) {
		t.Errorf("proposals %v, want %v", got, want)
	}
	if have.Items[0].Subtask != 100 {
		t.Errorf("first child linked to %d, want task 100 kept", have.Items[0].Subtask)
	}
	again := complete(t, s, "k2", childrenApproval("k2", 3))
	if again.Outcome != route.Duplicate || again.Reason != route.ReasonPlanApproved || again.Subtasks != nil {
		t.Errorf("approval again %+v, want plan-approved with no writes", again)
	}
	if n := actionCount(t, dbURL, action.CreateTask); n != 3 {
		t.Errorf("%d create-task actions, want the first approval's 3 alone", n)
	}
	if have, err := s.AgentSubtasksOf(ctx, planTask); err != nil || len(have.Items) != 3 {
		t.Errorf("subtasks %+v, %v; want the same 3", have.Items, err)
	}
	if plan, err := s.PlanOf(ctx, planTask); err != nil || plan.Approval == nil || plan.Approval.Revision != 1 {
		t.Errorf("approval %+v, %v; want revision 1 kept", plan.Approval, err)
	}
}

// TestPlanChildrenPastTheCapAtCommit: a children approval whose
// children no longer fit under the subtask cap at its commit (subtasks
// added since the router read) is refused whole: no approval, no
// proposal and no action, so approving again once there is room works.
func TestPlanChildrenPastTheCapAtCommit(t *testing.T) {
	s, dbURL := storetest.Open(t)
	seedSchedTask(t, dbURL, planTask, route.StatusWaitingOnYou, 0)
	propose(t, s, planTask, childRevision(2))
	states := make([]string, route.MaxAgentSubtasksPerTask-1)
	for i := range states {
		states[i] = proposed
	}
	complete(t, s, "k0", proposals("k0", planTask, false, states...))
	got := complete(t, s, "k1", childrenApproval("k1", 2))
	if got.Outcome != route.Reject || got.Reason != route.ReasonSubtaskCap || got.Plan != nil || got.Subtasks != nil {
		t.Fatalf("approval past the cap %+v, want the cap's refusal with no writes", got)
	}
	if plan, err := s.PlanOf(ctx, planTask); err != nil || plan.Approval != nil {
		t.Errorf("approval %+v, %v; want none", plan.Approval, err)
	}
	if st, err := s.PlanStateOf(ctx, planTask, 1); err != nil || st.Approved != 0 {
		t.Errorf("plan state %+v, %v; want no approved revision", st, err)
	}
	for _, kind := range []action.Kind{action.ApplyPlan, action.CreateTask} {
		if n := actionCount(t, dbURL, kind); n != 0 {
			t.Errorf("%d %s actions, want none", n, kind)
		}
	}
	var n int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM agent_subtasks`, nil, &n)
	if n != len(states) {
		t.Errorf("%d proposals stored, want the earlier %d alone", n, len(states))
	}
}
