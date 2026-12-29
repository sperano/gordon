package graph

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

const (
	// InboxLimit and BoardColumnLimit are the most tasks an inbox list
	// and a board column hold: the most recently changed.
	InboxLimit       = 200
	BoardColumnLimit = 200
	// MaxTranscriptLimit is the most entries a transcript page holds.
	MaxTranscriptLimit = 1000
	// DefaultTranscriptLimit is the schema's default limit, for a caller
	// passing null.
	DefaultTranscriptLimit = 200
)

// ErrBadProject refuses an empty board project: null is every project.
var ErrBadProject = errors.New("project must not be empty: pass null for every project")

// ErrBadLimit refuses a transcript limit outside 1 to MaxTranscriptLimit.
var ErrBadLimit = fmt.Errorf("limit must be an integer from 1 to %d", MaxTranscriptLimit)

// githubURL is where a pull request's page is.
const githubURL = "https://github.com/"

// task reads task id; nil when there is none.
func (r *Resolver) task(ctx context.Context, id int64) (*Task, error) {
	v, err := r.Store.TaskView(ctx, id)
	if errors.Is(err, store.ErrNoTask) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s, err := Summary(v)
	if err != nil {
		return nil, err
	}
	cores, memory, err := r.taskChoices(ctx, v.Row.Project)
	if err != nil {
		return nil, err
	}
	accounts, err := r.taskAccounts(ctx, v.Row.Project, v.Row.Agent)
	if err != nil {
		return nil, err
	}
	t := &Task{TaskSummary: s, Description: v.Description, DescriptionFormat: descriptionFormatOf(v.DescriptionFormat),
		MessageModes: r.taskMessageModes(v), Agents: r.taskAgents(v.Row.Project),
		MoveProjects: r.moveProjects(v.Row.Project), OpsTargets: r.taskOpsTargets(v.Row.Project), Cores: optional(v.Row.Cores), Memory: optional(v.Row.Memory),
		CoreChoices: cores, MemoryChoices: memory, Account: optional(v.Row.Account),
		AccountChoices: accounts}
	if v.Row.Origin == store.OriginProjectChat {
		// The router takes only an ask on it: no agent to pick, nowhere to move it.
		t.Agents, t.MoveProjects = []string{}, []string{}
	}
	return t, nil
}

// descriptionFormatOf is the schema's format of a stored one: Markdown,
// or else the imported HTML (the column's default).
func descriptionFormatOf(f store.DescriptionFormat) DescriptionFormat {
	if f == store.FormatMarkdown {
		return DescriptionFormatMarkdown
	}
	return DescriptionFormatHTML
}

// taskSummary is the summary of Gordon task id, nil when there is none.
func (r *Resolver) taskSummary(ctx context.Context, id int64) (*TaskSummary, error) {
	t, err := r.task(ctx, id)
	if t == nil || err != nil {
		return nil, err
	}
	return &t.TaskSummary, nil
}

// attachments reads Gordon task id's imported attachments.
func (r *Resolver) attachments(ctx context.Context, id int64) ([]Attachment, error) {
	list, err := r.Store.TaskAttachments(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]Attachment, len(list))
	for i, a := range list {
		out[i] = AttachmentOf(a)
	}
	return out, nil
}

// inboxStatuses are the statuses whose tasks the inbox lists, a
// section each.
var inboxStatuses = []store.TaskStatus{store.StatusWaitingOnYou, store.StatusReadyToMerge, store.StatusReview}

// inbox reads the open tasks waiting on the owner that the owner can
// act on: neither snoozed nor, when waiting on the owner, blocked by an
// open task (store.TaskQuery's Actionable). The tasks awaiting the
// owner's go (proposed subtasks and tasks whose plan waits for
// approval) have a section of their own, whatever their status, the
// most recently changed first; the others, one section per status. One
// read has them all, so a task is in exactly one section.
func (r *Resolver) inbox(ctx context.Context) (*Inbox, error) {
	q := store.TaskQuery{Statuses: inboxStatuses, Limit: InboxLimit,
		Actionable: true, SplitApproval: true, ApprovalAnyStatus: true, PlanApproval: true}
	views, totals, err := r.Store.Tasks(ctx, q)
	if err != nil {
		return nil, err
	}
	in := &Inbox{WaitingOnYou: []TaskSummary{}, ReadyToMerge: []TaskSummary{}, Review: []TaskSummary{}}
	sections := map[store.TaskStatus]*[]TaskSummary{store.StatusWaitingOnYou: &in.WaitingOnYou,
		store.StatusReadyToMerge: &in.ReadyToMerge, store.StatusReview: &in.Review}
	for _, v := range views {
		if q.AwaitsApproval(v) {
			continue
		}
		s, err := Summary(v)
		if err != nil {
			return nil, err
		}
		if section, ok := sections[v.Row.Status]; ok {
			*section = append(*section, s)
		}
	}
	lane, err := approvalLane(q, views, totals)
	if err != nil {
		return nil, err
	}
	in.AwaitingApproval = lane.Tasks
	return in, nil
}

// board reads project's tasks (every project's but the archived ones'
// when nil), one column per status in AllTaskStatus order, and the open
// tasks awaiting the owner's go in their own lane, out of their
// status's column. An empty project is refused: the store reads "" as
// every project, which would answer a mislabelled board.
func (r *Resolver) board(ctx context.Context, project *string) (*Board, error) {
	q := store.TaskQuery{Limit: BoardColumnLimit, HideArchived: project == nil, SplitApproval: true}
	if project != nil {
		if *project == "" {
			return nil, ErrBadProject
		}
		q.Project = *project
	}
	columns := make([]BoardColumn, len(AllTaskStatus))
	index := map[store.TaskStatus]int{}
	for i, st := range AllTaskStatus {
		columns[i] = BoardColumn{Status: st, Tasks: []TaskSummary{}}
		index[storeStatus(st)] = i
		q.Statuses = append(q.Statuses, storeStatus(st))
	}
	views, totals, err := r.Store.Tasks(ctx, q)
	if err != nil {
		return nil, err
	}
	approval, err := approvalLane(q, views, totals)
	if err != nil {
		return nil, err
	}
	for lane, total := range totals {
		if i, ok := index[lane.Status]; ok {
			columns[i].Total = total
		}
	}
	ids := make([]int64, 0, len(views))
	for _, v := range views {
		ids = append(ids, v.ID)
		if q.AwaitsApproval(v) {
			continue
		}
		s, err := Summary(v)
		if err != nil {
			return nil, err
		}
		i := index[v.Row.Status]
		columns[i].Tasks = append(columns[i].Tasks, s)
	}
	parents, err := r.boardParents(ctx, ids)
	if err != nil {
		return nil, err
	}
	return &Board{Project: project, Columns: columns, NeedsApproval: approval, Parents: parents}, nil
}

// approvalLane is the lane of the tasks awaiting the owner's go
// (q.AwaitsApproval) among views (read with q, whose SplitApproval
// limits them as one lane): the most recently changed first, and their
// count.
func approvalLane(q store.TaskQuery, views []store.TaskView, totals map[store.TaskLane]int) (*BoardLane, error) {
	lane := &BoardLane{Total: totals[store.ApprovalLane], Tasks: []TaskSummary{}}
	var awaiting []store.TaskView
	for _, v := range views {
		if q.AwaitsApproval(v) {
			awaiting = append(awaiting, v)
		}
	}
	slices.SortStableFunc(awaiting, func(a, b store.TaskView) int {
		return cmp.Or(b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(b.ID, a.ID))
	})
	for _, v := range awaiting {
		s, err := Summary(v)
		if err != nil {
			return nil, err
		}
		lane.Tasks = append(lane.Tasks, s)
	}
	return lane, nil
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

// taskGraph reads task id, its subtasks, the blocked-by edges between
// them and each subtask's last message; nil when there is no such task.
func (r *Resolver) taskGraph(ctx context.Context, id int64) (*TaskGraph, error) {
	t, err := r.task(ctx, id)
	if t == nil || err != nil {
		return nil, err
	}
	related, err := r.Store.RelatedViews(ctx, id)
	if err != nil {
		return nil, err
	}
	g := &TaskGraph{Task: &t.TaskSummary, Subtasks: []TaskSummary{}, Edges: []GraphEdge{}, LastMessages: []TaskMessage{}}
	var subs []store.TaskView
	var ids []int64
	for _, rel := range related {
		if rel.Kind != store.RelatedSubtask {
			continue
		}
		s, err := Summary(rel.Task)
		if err != nil {
			return nil, err
		}
		g.Subtasks = append(g.Subtasks, s)
		subs, ids = append(subs, rel.Task), append(ids, rel.Task.ID)
	}
	edges, err := r.subtaskEdges(ctx, g, ids)
	if err != nil {
		return nil, err
	}
	if g.Schedule, err = r.schedule(ctx, t.Project, subs, edges); err != nil {
		return nil, err
	}
	return g, r.markProposed(ctx, t, g.Schedule)
}

// markProposed shows PROPOSED each subtask of t whose agent proposal
// waits for the owner's go: the scheduler never starts it before.
func (r *Resolver) markProposed(ctx context.Context, t *Task, s *ChainSchedule) error {
	if len(s.Nodes) == 0 {
		return nil
	}
	proposed, err := r.proposedTasks(ctx, int64(t.ID))
	if err != nil {
		return err
	}
	for i := range s.Nodes {
		if proposed[int64(s.Nodes[i].Task)] && s.Nodes[i].State != ScheduleStateFinished {
			s.Nodes[i].State = ScheduleStateProposed
		}
	}
	return nil
}

// subtaskEdges reads the last messages of the subtasks ids into g, and
// the blocked-by edges between them.
func (r *Resolver) subtaskEdges(ctx context.Context, g *TaskGraph, ids []int64) ([]store.BlockedByEdge, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var err error
	if g.LastMessages, err = r.lastMessages(ctx, ids); err != nil || len(ids) < 2 {
		return nil, err
	}
	edges, err := r.Store.BlockedByAmong(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, e := range edges {
		g.Edges = append(g.Edges, GraphEdge{Task: ID(e.Task), BlockedBy: ID(e.BlockedBy)})
	}
	return edges, nil
}

// lastMessages reads the last message of each of the tasks ids.
func (r *Resolver) lastMessages(ctx context.Context, ids []int64) ([]TaskMessage, error) {
	messages, err := r.Store.LastMessages(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]TaskMessage, len(messages))
	for i, m := range messages {
		e := Entry(m.Entry)
		out[i] = TaskMessage{Task: ID(m.Task), Entry: &e}
	}
	return out, nil
}

// relations reads the tasks related to task id, by kind.
func (r *Resolver) relations(ctx context.Context, id int64) (*Relations, error) {
	related, err := r.Store.RelatedViews(ctx, id)
	if err != nil {
		return nil, err
	}
	rel := &Relations{Parents: []TaskSummary{}, Subtasks: []TaskSummary{}, BlockedBy: []TaskSummary{},
		Blocking: []TaskSummary{}, Related: []TaskSummary{}}
	lists := map[store.RelatedKind]*[]TaskSummary{store.RelatedParent: &rel.Parents,
		store.RelatedSubtask: &rel.Subtasks, store.RelatedBlockedBy: &rel.BlockedBy,
		store.RelatedBlocking: &rel.Blocking, store.RelatedRelated: &rel.Related}
	for _, v := range related {
		list, ok := lists[v.Kind]
		if !ok {
			return nil, fmt.Errorf("unknown relation kind %q", v.Kind)
		}
		s, err := Summary(v.Task)
		if err != nil {
			return nil, err
		}
		*list = append(*list, s)
	}
	return rel, nil
}

// pullRequests reads a task's agent pull requests.
func (r *Resolver) pullRequests(ctx context.Context, taskID int64) ([]PullRequest, error) {
	links, err := r.Store.TaskPullRequests(ctx, taskID)
	if err != nil {
		return nil, err
	}
	out := make([]PullRequest, len(links))
	for i, l := range links {
		out[i] = pullRequestOf(l)
	}
	return out, nil
}

// boardPullRequests reads the agent pull requests of b's tasks, those
// of its columns and of needsApproval, in one store read: an entry per
// task with any, ordered by task id.
func (r *Resolver) boardPullRequests(ctx context.Context, b *Board) ([]TaskPullRequests, error) {
	tasks := slices.Clone(b.NeedsApproval.Tasks)
	for _, c := range b.Columns {
		tasks = append(tasks, c.Tasks...)
	}
	slices.SortFunc(tasks, func(a, b TaskSummary) int { return cmp.Compare(a.ID, b.ID) })
	return r.tasksPullRequests(ctx, tasks)
}

// tasksPullRequests reads the agent pull requests of tasks in one
// store read: an entry per task with any, in tasks' order.
func (r *Resolver) tasksPullRequests(ctx context.Context, tasks []TaskSummary) ([]TaskPullRequests, error) {
	ids := make([]int64, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, int64(t.ID))
	}
	out := []TaskPullRequests{}
	if len(ids) == 0 {
		return out, nil
	}
	links, err := r.Store.PullRequestsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	byTask := map[int64][]PullRequest{}
	for _, l := range links {
		byTask[l.TaskID] = append(byTask[l.TaskID], pullRequestOf(l))
	}
	for _, t := range tasks {
		if prs := byTask[int64(t.ID)]; len(prs) > 0 {
			out = append(out, TaskPullRequests{Task: t.ID, PullRequests: prs})
		}
	}
	return out, nil
}

// boardQueueBlockers reads the open blocker of each Queued task of b's
// columns that has one: the board's exact wait reason for that column, in
// one store read.
func (r *Resolver) boardQueueBlockers(ctx context.Context, b *Board) ([]TaskBlocker, error) {
	out := []TaskBlocker{}
	var ids []int64
	for _, c := range b.Columns {
		if c.Status != TaskStatusQueued {
			continue
		}
		for _, t := range c.Tasks {
			ids = append(ids, int64(t.ID))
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

// pullRequestOf is the PullRequest of a stored link.
func pullRequestOf(l store.PRLink) PullRequest {
	return PullRequest{Repository: l.Repository, Number: l.Number,
		URL: fmt.Sprintf("%s%s/pull/%d", githubURL, l.Repository, l.Number), MergeSha: optional(l.MergeSHA)}
}

// runs reads the runs of the task of Gordon id key, its pull requests'
// runs included.
func (r *Resolver) runs(ctx context.Context, key int64) ([]Run, error) {
	views, err := r.Store.TaskRuns(ctx, key)
	if err != nil {
		return nil, err
	}
	out := make([]Run, len(views))
	for i, v := range views {
		out[i] = Run{Name: v.Name, Family: v.Family, Agent: optional(v.Variant), Account: optional(v.Account), State: v.State,
			Phase: optional(v.Phase), Restartable: route.Restartable(v.Family), Generation: v.Generation, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
			End: runEnd(v.End)}
	}
	r.addRunPods(ctx, out)
	return out, nil
}

// runFinished is a stored run's finished state.
const runFinished = "finished"

// addRunPods sets the pod of each run not finished that has a live one;
// without a pod reader, or when its read fails (it logs why), none.
func (r *Resolver) addRunPods(ctx context.Context, runs []Run) {
	if r.Pods == nil {
		return
	}
	var live []string
	for _, rn := range runs {
		if rn.State != runFinished && !slices.Contains(live, rn.Name) {
			live = append(live, rn.Name)
		}
	}
	if len(live) == 0 {
		return
	}
	names, err := r.Pods.RunPods(ctx, live)
	if err != nil {
		return
	}
	for i := range runs {
		if p, ok := names[runs[i].Name]; ok && runs[i].State != runFinished {
			runs[i].Pod = &p
		}
	}
}

// runEnd is the RunEnd of a stored end, nil for none.
func runEnd(e *store.RunEnd) *RunEnd {
	if e == nil {
		return nil
	}
	out := &RunEnd{Phase: e.Phase, Message: optional(e.Message), Response: optional(e.Response),
		StartedAt: e.Started, CompletedAt: e.Completed, HeadSha: optional(e.HeadSHA), ExitCode: e.ExitCode,
		Reason: optional(e.Reason)}
	if d, ok := e.Duration(); ok {
		secs := int(d.Seconds())
		out.DurationSeconds = &secs
	}
	return out
}

// transcript reads a page of task id's transcript.
func (r *Resolver) transcript(ctx context.Context, id int64, after *ID, limit *int) (*TranscriptPage, error) {
	n := DefaultTranscriptLimit
	if limit != nil {
		n = *limit
	}
	if n < 1 || n > MaxTranscriptLimit {
		return nil, ErrBadLimit
	}
	var from int64
	if after != nil {
		from = int64(*after)
	}
	records, err := r.Store.TaskTranscript(ctx, id, from, n)
	if err != nil {
		return nil, err
	}
	page := &TranscriptPage{Entries: make([]TranscriptEntry, len(records))}
	for i, e := range records {
		page.Entries[i] = Entry(e)
	}
	if len(records) == n {
		last := ID(records[len(records)-1].ID)
		page.Next = &last
	}
	return page, nil
}
