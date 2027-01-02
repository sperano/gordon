package graph

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// planOverrides are the choices an approvePlan sets in place of its
// revision's, nil when it gives none (a null or "" argument gives none).
func planOverrides(agent, effort, cores, memory *string) *event.CommandPlanChoices {
	p := event.CommandPlanChoices{Agent: deref(agent), Effort: deref(effort), Cores: deref(cores), Memory: deref(memory)}
	if !p.Any() {
		return nil
	}
	return &p
}

// planOf reads task's plan.
func (r *Resolver) planOf(ctx context.Context, task *Task) (store.TaskPlan, error) {
	return r.Store.PlanOf(ctx, int64(task.ID))
}

// latestPlan is task's latest plan revision, nil without a plan.
func (r *Resolver) latestPlan(ctx context.Context, task *Task) (*PlanRevision, error) {
	p, err := r.planOf(ctx, task)
	if err != nil || p.Latest() == nil {
		return nil, err
	}
	rev := planRevision(*p.Latest(), p)
	return &rev, nil
}

// planRevisions are every revision of task's plan, oldest first.
func (r *Resolver) planRevisions(ctx context.Context, task *Task) ([]PlanRevision, error) {
	p, err := r.planOf(ctx, task)
	if err != nil {
		return nil, err
	}
	out := make([]PlanRevision, len(p.Revisions))
	for i, rev := range p.Revisions {
		out[i] = planRevision(rev, p)
	}
	return out, nil
}

// planApproval is the approval of task's plan, nil before one.
func (r *Resolver) planApproval(ctx context.Context, task *Task) (*PlanApproval, error) {
	p, err := r.planOf(ctx, task)
	if err != nil || p.Approval == nil {
		return nil, err
	}
	return planApproval(*p.Approval), nil
}

// planRevision is the schema's view of a stored revision of plan.
func planRevision(s store.PlanRevisionRecord, plan store.TaskPlan) PlanRevision {
	at := s.CreatedAt
	out := PlanRevision{Revision: s.Revision, Title: s.Title, Brief: s.Brief, Outcome: s.Outcome, Scope: s.Scope,
		Exclusions: emptyIfNil(s.Exclusions), AcceptanceCriteria: emptyIfNil(s.Acceptance),
		Assumptions: emptyIfNil(s.Assumptions), OpenQuestions: emptyIfNil(s.Questions),
		Shape: PlanShapeTask, Children: []PlanChild{}, Author: s.Author, CreatedAt: &at, KeptAt: plan.KeptAt(s.Revision)}
	if s.Shape != route.PlanShapeChildren {
		out.Task = planChoices(s.Task)
		out.Rationale = optional(s.Rationale)
		return out
	}
	out.Shape = PlanShapeChildren
	for i, c := range s.Children {
		out.Children = append(out.Children, PlanChild{Position: i, Title: c.Title, Brief: c.Brief,
			Choices: planChoices(c.PlanChoices), BlockedBy: emptyIfNil(c.BlockedBy)})
	}
	return out
}

// planApproval is the schema's view of a stored approval.
func planApproval(s store.PlanApprovalRecord) *PlanApproval {
	out := &PlanApproval{Revision: s.Revision, ApprovedAt: s.ApprovedAt, Applied: s.Applied,
		Resolved: []PlanChoices{}}
	if t := s.Resolved.Task; t != nil {
		out.Resolved = append(out.Resolved, *planChoices(*t))
	}
	for _, c := range s.Resolved.Children {
		out.Resolved = append(out.Resolved, *planChoices(c))
	}
	if !s.Applied {
		return out
	}
	title := s.Original.Title
	out.OriginalTitle = &title
	if d := s.Original.Description; d.Set {
		text, format := d.Text, descriptionFormatOf(d.Format)
		out.OriginalDescription, out.OriginalDescriptionFormat = &text, &format
	}
	return out
}

// planChoices is the schema's view of stored choices: "" is null.
func planChoices(c route.PlanChoices) *PlanChoices {
	return &PlanChoices{Agent: optional(c.Agent), Effort: optional(c.Effort),
		Cores: optional(c.Cores), Memory: optional(c.Memory)}
}

// emptyIfNil is in, or an empty slice for nil, so a list answers [] not null.
func emptyIfNil[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

// boardPlanningColumns are the only statuses a planning request ever
// leaves a task in while it is pending (Backlog) or just answered
// (Waiting on you): the board's planning badge is never shown elsewhere,
// so boardPlanning reads no other column's tasks.
var boardPlanningColumns = []TaskStatus{TaskStatusBacklog, TaskStatusWaitingOnYou}

// boardPlanning reads the planning activity of each task of b's Backlog
// and Waiting on you columns, and of its lanes' tasks of those statuses,
// that has one, in one store read, like boardPullRequests.
func (r *Resolver) boardPlanning(ctx context.Context, b *Board) ([]TaskPlanning, error) {
	out := []TaskPlanning{}
	var ids []int64
	for _, c := range b.Columns {
		if slices.Contains(boardPlanningColumns, c.Status) {
			ids = appendIDs(ids, c.Tasks, nil)
		}
	}
	for _, lane := range []*BoardLane{b.NeedsApproval, b.PlanningLane, b.Blocked} {
		ids = appendIDs(ids, lane.Tasks, boardPlanningColumns)
	}
	slices.Sort(ids)
	if len(ids) == 0 {
		return out, nil
	}
	planning, err := r.Store.PlanningOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, p := range planning {
		out = append(out, TaskPlanning{Task: ID(p.Task), Planning: planningActivity(p.PlanningRecord)})
	}
	return out, nil
}

// appendIDs appends to ids the ids of tasks whose status is one of
// statuses (every task's for nil).
func appendIDs(ids []int64, tasks []TaskSummary, statuses []TaskStatus) []int64 {
	for _, t := range tasks {
		if statuses == nil || slices.Contains(statuses, t.Status) {
			ids = append(ids, int64(t.ID))
		}
	}
	return ids
}

// planningStates are the schema's planning states by the stored ones.
var planningStates = map[string]PlanningState{route.PlanningWaiting: PlanningStateWaitingForSession,
	route.PlanningActive: PlanningStatePlanning, route.PlanningNeedsAnswer: PlanningStateNeedsYourAnswer,
	route.PlanningReady: PlanningStatePlanReady, route.PlanningSuperseded: PlanningStateSuperseded,
	route.PlanningFailed: PlanningStateFailed}

// planning is task's latest planning request, nil for a task never
// planned.
func (r *Resolver) planning(ctx context.Context, task *Task) (*PlanningActivity, error) {
	p, err := r.planOf(ctx, task)
	if err != nil || p.Planning == nil {
		return nil, err
	}
	return planningActivity(*p.Planning), nil
}

// planningActivity is a stored planning record as the schema shows it.
func planningActivity(p store.PlanningRecord) *PlanningActivity {
	return &PlanningActivity{State: planningStates[p.State], Reason: optional(p.Reason),
		RequestedAt: p.RequestedAt, UpdatedAt: p.UpdatedAt, BaseRevision: p.BaseRevision}
}
