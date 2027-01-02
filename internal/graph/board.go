package graph

import (
	"cmp"
	"context"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// board reads project's tasks (every project's but the archived ones'
// when nil), one column per status in AllTaskStatus order, the open
// tasks awaiting the owner's go in their own lane (the inbox's rule:
// proposals and unapproved plans, but a plan kept for later, which stays
// in the backlog), those whose plan is being drafted in another
// (store.TaskQuery.Planning), and the Queued ones waiting on another task
// in a third (store.TaskQuery.Blocked), each out of their status's column.
// An empty project is refused: the store reads "" as every project,
// which would answer a mislabelled board.
func (r *Resolver) board(ctx context.Context, project *string) (*Board, error) {
	q := store.TaskQuery{Limit: BoardColumnLimit, HideArchived: project == nil, SplitApproval: true,
		PlanApproval: true, LeaveKeptPlans: true, SplitBlocked: true, SplitPlanning: true}
	if project != nil {
		if *project == "" {
			return nil, ErrBadProject
		}
		q.Project = *project
	}
	for _, st := range AllTaskStatus {
		q.Statuses = append(q.Statuses, storeStatus(st))
	}
	views, totals, err := r.Store.Tasks(ctx, q)
	if err != nil {
		return nil, err
	}
	b := &Board{Project: project}
	if b.NeedsApproval, err = boardLane(views, totals, q, store.ApprovalLane); err != nil {
		return nil, err
	}
	if b.PlanningLane, err = boardLane(views, totals, q, store.PlanningLane); err != nil {
		return nil, err
	}
	if b.Blocked, err = boardLane(views, totals, q, store.BlockedLane); err != nil {
		return nil, err
	}
	if b.Columns, err = boardColumns(views, totals, q); err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(views))
	for _, v := range views {
		ids = append(ids, v.ID)
	}
	if b.Parents, err = r.boardParents(ctx, ids); err != nil {
		return nil, err
	}
	return b, nil
}

// boardColumns are the board's status columns, in AllTaskStatus order:
// the views (read with q) and totals of each status's lane, without the
// tasks q puts in another lane.
func boardColumns(views []store.TaskView, totals map[store.TaskLane]int, q store.TaskQuery) ([]BoardColumn, error) {
	columns := make([]BoardColumn, len(AllTaskStatus))
	index := map[store.TaskStatus]int{}
	for i, st := range AllTaskStatus {
		columns[i] = BoardColumn{Status: st, Tasks: []TaskSummary{}, Total: totals[store.TaskLane{Status: storeStatus(st)}]}
		index[storeStatus(st)] = i
	}
	for _, v := range views {
		i, ok := index[v.Row.Status]
		if !ok || q.LaneOf(v) != (store.TaskLane{Status: v.Row.Status}) {
			continue
		}
		s, err := Summary(v)
		if err != nil {
			return nil, err
		}
		columns[i].Tasks = append(columns[i].Tasks, s)
	}
	return columns, nil
}

// boardLane is lane (one q splits out of the status lanes) among views
// (read with q, which limits it as one lane): its tasks, the most
// recently changed first, and their count.
func boardLane(views []store.TaskView, totals map[store.TaskLane]int, q store.TaskQuery, lane store.TaskLane) (*BoardLane, error) {
	out := &BoardLane{Total: totals[lane], Tasks: []TaskSummary{}}
	var in []store.TaskView
	for _, v := range views {
		if q.LaneOf(v) == lane {
			in = append(in, v)
		}
	}
	slices.SortStableFunc(in, func(a, b store.TaskView) int {
		return cmp.Or(b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(b.ID, a.ID))
	})
	for _, v := range in {
		s, err := Summary(v)
		if err != nil {
			return nil, err
		}
		out.Tasks = append(out.Tasks, s)
	}
	return out, nil
}

// boardParents reads the first parent of each of the tasks ids.
func (r *Resolver) boardParents(ctx context.Context, ids []int64) ([]BoardParent, error) {
	out := []BoardParent{}
	if len(ids) == 0 {
		return out, nil
	}
	parents, err := r.Store.FirstParents(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, p := range parents {
		s, err := Summary(p.Parent)
		if err != nil {
			return nil, err
		}
		out = append(out, BoardParent{Task: ID(p.Task), Parent: &s})
	}
	return out, nil
}

// boardPullRequests reads the agent pull requests of b's tasks, those
// of its columns, of needsApproval, of planningLane and of blocked, in
// one store read: an entry per task with any, ordered by task id.
func (r *Resolver) boardPullRequests(ctx context.Context, b *Board) ([]TaskPullRequests, error) {
	tasks := slices.Concat(b.NeedsApproval.Tasks, b.PlanningLane.Tasks, b.Blocked.Tasks)
	for _, c := range b.Columns {
		tasks = append(tasks, c.Tasks...)
	}
	slices.SortFunc(tasks, func(a, b TaskSummary) int { return cmp.Compare(a.ID, b.ID) })
	return r.tasksPullRequests(ctx, tasks)
}

// boardQueueBlockers reads the open blocker of each task of b's columns
// and of its blocked lane that has one: the board's exact wait reason (a
// Queued task's) or what holds a task only the owner starts (a Backlog
// or Waiting on you one's), in one store read, ordered by task id: every
// Queued task, and each Backlog or Waiting on you one an open task blocks
// (openBlockers). A task under way (Running, in review) is held by
// nothing its blockers do, so it is read for none.
func (r *Resolver) boardQueueBlockers(ctx context.Context, b *Board) ([]TaskBlocker, error) {
	out := []TaskBlocker{}
	ids := appendIDs(nil, b.Blocked.Tasks, nil)
	for _, c := range b.Columns {
		switch c.Status {
		case TaskStatusQueued:
			ids = appendIDs(ids, c.Tasks, nil)
		case TaskStatusBacklog, TaskStatusWaitingOnYou:
			ids = appendBlocked(ids, c.Tasks)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	blockers, err := r.Store.FirstOpenBlockers(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, blocked := range blockers {
		s, err := Summary(blocked.Blocker)
		if err != nil {
			return nil, err
		}
		out = append(out, TaskBlocker{Task: ID(blocked.Task), Blocker: &s})
	}
	return out, nil
}

// appendBlocked appends to ids the ids of the tasks an open task blocks.
func appendBlocked(ids []int64, tasks []TaskSummary) []int64 {
	for _, t := range tasks {
		if t.OpenBlockers > 0 {
			ids = append(ids, int64(t.ID))
		}
	}
	return ids
}
