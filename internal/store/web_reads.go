package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// The web app's reads (internal/graph): a task's fields with its ids and
// times, the tasks around it, its runs and pull requests. The web role
// (Roles.Web) may run every one of them; its one write is the board's
// start and close commands (AcceptWebCommand).

// TaskView is a task row with its Gordon id and times.
type TaskView struct {
	ID        int64
	Row       TaskRow
	CreatedAt time.Time
	UpdatedAt time.Time
	// Archived is a task the retired import archived: read-only.
	Archived bool
	// Deleted is a task the owner deleted (the delete command): left out
	// of Tasks.
	Deleted bool
	// Description is the task's description in DescriptionFormat
	// (TaskView only; nil while the row has none).
	Description       *string
	DescriptionFormat DescriptionFormat
	// Snooze is the owner's snooze on the task.
	Snooze Snooze
	// OpenBlockers counts the tasks blocking it that are neither done nor
	// won't do.
	OpenBlockers int
	// Priority is the owner's priority of the task (normal by default).
	Priority TaskPriority
	// AwaitingApproval is an open agent's subtask whose proposal waits for
	// the owner's go (agent_subtasks state proposed): it never starts
	// before it.
	AwaitingApproval bool
	// PlanAwaitingApproval is a task whose plan waits for the owner's
	// go (planAwaitingApproval): kept apart from AwaitingApproval, which
	// gates subtask approvals.
	PlanAwaitingApproval bool
	// PlanKept is a task whose latest plan revision the owner kept for
	// later (latestPlanKept): back in the backlog until the owner returns to it.
	PlanKept bool
	// PlanningPending is a task whose latest planning request is under
	// way (route.PlanningPending): queued for its project's Session or
	// being drafted there.
	PlanningPending bool
	// Tags are the owner's tags on the task, by name.
	Tags []TaskTag
}

// RelatedView is a task related to another, and how (RelatedKind).
type RelatedView struct {
	Kind RelatedKind
	Task TaskView
}

// TaskQuery selects tasks by status: the tasks of Project ("" for every
// project) whose status is one of Statuses, at most Limit of each status,
// the most recently changed.
type TaskQuery struct {
	Project  string
	Statuses []TaskStatus
	Limit    int
	// HideArchived leaves out the tasks of the archived projects
	// (project_marks).
	HideArchived bool
	// Actionable leaves out the tasks the owner cannot act on yet (the
	// inbox's): snoozed ones (a timed snooze not over yet, or one until
	// the blockers settle) and the ones waiting on the owner while a task
	// blocking them is open.
	Actionable bool
	// SplitApproval limits and counts the tasks awaiting the owner's go
	// (TaskView.AwaitingApproval) as one lane of their own, whatever
	// their status, apart from their status's. Without it, every task is
	// in its status's lane.
	SplitApproval bool
	// ApprovalAnyStatus also selects the tasks awaiting the owner's go
	// (TaskView.AwaitingApproval) whose status is not in Statuses, so one
	// read (one snapshot) has both the status lanes and the approval lane
	// (the inbox's).
	ApprovalAnyStatus bool
	// PlanApproval counts a task whose plan waits for the owner's go
	// (TaskView.PlanAwaitingApproval) as awaiting approval too, in the
	// approval lane and in ApprovalAnyStatus's selection (the inbox's).
	PlanApproval bool
	// LeaveKeptPlans leaves a plan kept for later (TaskView.PlanKept) out
	// of PlanApproval's count: its task stays in its status's lane (the
	// board's Backlog, badged Plan kept).
	LeaveKeptPlans bool
	// SplitBlocked limits and counts the Queued tasks waiting on another
	// task (TaskQuery.Blocked) as one lane of their own (BlockedLane), apart
	// from their status's (the board's). A task SplitApproval puts in the
	// approval lane stays there, and so does one SplitPlanning puts in
	// the planning lane.
	SplitBlocked bool
	// SplitPlanning limits and counts the tasks of PlanningLaneStatuses
	// whose planning request is under way (TaskView.PlanningPending) as
	// one lane of their own (PlanningLane), apart from their status's
	// (the board's). A task SplitApproval puts in the approval lane stays
	// there.
	SplitPlanning bool
}

// LaneOf is the lane of task v in q's read: ApprovalLane when q splits
// them (SplitApproval) and v awaits approval (AwaitsApproval),
// PlanningLane when q splits those (Planning), BlockedLane when q splits
// those (Blocked), else its status's.
func (q TaskQuery) LaneOf(v TaskView) TaskLane {
	if q.SplitApproval && q.AwaitsApproval(v) {
		return ApprovalLane
	}
	if q.Planning(v) {
		return PlanningLane
	}
	if q.Blocked(v) {
		return BlockedLane
	}
	return TaskLane{Status: v.Row.Status}
}

// TaskLane is a group of tasks Tasks limits and counts: a status's, or,
// when the query splits them, the one of the tasks awaiting approval
// (TaskQuery.SplitApproval), of the blocked ones (SplitBlocked) or of
// the ones being planned (SplitPlanning), whose Status is empty.
type TaskLane struct {
	Status           TaskStatus
	AwaitingApproval bool
	Blocked          bool
	Planning         bool
}

// ApprovalLane is the lane of the tasks awaiting approval.
var ApprovalLane = TaskLane{AwaitingApproval: true}

// BlockedLane is the lane of the tasks waiting on another task.
var BlockedLane = TaskLane{Blocked: true}

// PlanningLane is the lane of the tasks whose plan is being drafted.
var PlanningLane = TaskLane{Planning: true}

// BlockedByEdge is a blocked-by relation by Gordon ids: Task is blocked
// by BlockedBy.
type BlockedByEdge struct {
	Task      int64
	BlockedBy int64
}

// ParentView is a task's parent: Task is the subtask's Gordon id.
type ParentView struct {
	Task   int64
	Parent TaskView
}

// taskViewColumns are a TaskView's columns of tasks t, in scanTaskView's
// order.
var taskViewColumns = `t.id, t.id, t.project, t.title, t.status, t.mode, coalesce(t.ops_target, ''),
	coalesce(t.agent, ''),
	coalesce(t.effort, ''), t.flag_local, t.flag_manual_steps, t.flag_fix_suggestions, coalesce(t.cores, ''),
	coalesce(t.memory, ''), coalesce(t.account, ''), t.flag_auto_merge, coalesce(t.origin, ''), t.created_at, t.updated_at,
	t.archived_at IS NOT NULL, t.deleted_at IS NOT NULL,
	CASE WHEN t.snoozed_until > now() THEN t.snoozed_until END, t.snoozed_for_blockers, ` + openBlockers + `,
	coalesce(t.priority, ''), ` + awaitingApproval + `, ` + planAwaitingApproval + `, ` + latestPlanKept + `, ` + planningPending + `, ` +
	taskTagNames + `, ` + taskTagColors

// latestPlanKept is SQL true for a task t whose latest plan revision the owner
// kept for later.
const latestPlanKept = `EXISTS (SELECT 1 FROM task_plans pk_p WHERE pk_p.task_id = t.id AND pk_p.kept_revision = pk_p.latest)`

// openBlockers is SQL counting the open tasks blocking task t: neither
// done nor won't do.
const openBlockers = `(SELECT count(*) FROM task_relations ob_r JOIN tasks ob_t ON ob_t.id = ob_r.other_id
	WHERE ob_r.task_id = t.id AND ob_r.kind = 'blocked_by' AND ob_t.status NOT IN ('done', 'wont_do'))`

// awaitingApproval is SQL true for an open task t that is an agent's
// subtask still proposed: it waits for the owner's go. A proposal names
// its subtask by Gordon id.
const awaitingApproval = `(t.status NOT IN ('done', 'wont_do') AND EXISTS (SELECT 1 FROM agent_subtasks aw_a
	WHERE aw_a.subtask = t.id AND aw_a.state = 'proposed'))`

// notActionable is SQL true for a task t the owner cannot act on yet
// (TaskQuery.Actionable).
const notActionable = `(coalesce(t.snoozed_until > now(), false) OR t.snoozed_for_blockers
	OR (t.status = 'waiting_on_you' AND ` + openBlockers + ` > 0))`

// scanTaskView scans taskViewColumns after the leading destinations.
func scanTaskView(row pgx.Row, leading ...any) (TaskView, error) {
	var v TaskView
	var status, mode, origin, priority string
	var tagNames, tagColors []string
	dest := append(leading, &v.ID, &v.Row.ID, &v.Row.Project, &v.Row.Title, &status, &mode, &v.Row.OpsTarget,
		&v.Row.Agent, &v.Row.Effort, &v.Row.Local, &v.Row.ManualSteps, &v.Row.FixSuggestions, &v.Row.Cores,
		&v.Row.Memory, &v.Row.Account, &v.Row.AutoMerge, &origin, &v.CreatedAt,
		&v.UpdatedAt, &v.Archived, &v.Deleted, &v.Snooze.Until, &v.Snooze.ForBlockers, &v.OpenBlockers, &priority,
		&v.AwaitingApproval, &v.PlanAwaitingApproval, &v.PlanKept, &v.PlanningPending, &tagNames, &tagColors)
	err := row.Scan(dest...)
	v.Tags = taskTags(tagNames, tagColors)
	v.Row.Status, v.Row.Mode, v.Row.Origin, v.Priority = TaskStatus(status), TaskMode(mode), TaskOrigin(origin),
		storedPriority(priority)
	return v, err
}

// TaskView reads Gordon task id, its description included; ErrNoTask
// when there is none.
func (s *Store) TaskView(ctx context.Context, id int64) (TaskView, error) {
	var desc *string
	var format string
	v, err := scanTaskView(s.pool.QueryRow(ctx, `SELECT t.description, t.description_format, `+taskViewColumns+`
		FROM tasks t WHERE t.id = $1`, id), &desc, &format)
	v.Description, v.DescriptionFormat = desc, DescriptionFormat(format)
	if errors.Is(err, pgx.ErrNoRows) {
		return TaskView{}, ErrNoTask
	}
	return v, err
}

// Tasks reads the tasks q selects, excluding deleted and internal
// orchestration tasks, each lane's most recently changed first (then the highest
// id), ordered by status, and how many tasks each lane has in all; a lane
// without tasks has no count.
func (s *Store) Tasks(ctx context.Context, q TaskQuery) ([]TaskView, map[TaskLane]int, error) {
	statuses := make([]string, len(q.Statuses))
	for i, st := range q.Statuses {
		statuses[i] = string(st)
	}
	rows, err := s.pool.Query(ctx, tasksQuery, statuses, q.Project, q.Limit, q.HideArchived, q.Actionable,
		q.SplitApproval, q.ApprovalAnyStatus, q.PlanApproval, q.SplitBlocked, q.LeaveKeptPlans, q.SplitPlanning)
	if err != nil {
		return nil, nil, err
	}
	totals := map[TaskLane]int{}
	views, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TaskView, error) {
		var total int
		v, err := scanTaskView(r, &total)
		totals[q.LaneOf(v)] = total
		return v, err
	})
	return views, totals, err
}

// proposedAwaiting is awaitingApproval for Tasks' queries: the
// proposals are read once (the proposed CTE), not per task.
const proposedAwaiting = `(t.status NOT IN ('done', 'wont_do') AND t.id IN (SELECT subtask FROM proposed))`

// laneAwaiting is SQL true for a task t that Tasks counts as awaiting
// approval (TaskQuery.AwaitsApproval; $8 PlanApproval, $10
// LeaveKeptPlans).
var laneAwaiting = `(` + proposedAwaiting + ` OR ($8 AND ` + planAwaitingApproval + ` AND NOT ($10 AND ` + latestPlanKept + `)))`

// selectedTask is SQL true for a task t that Tasks' parameters select
// ($1 statuses, $2 project, $4 to $8 TaskQuery's flags).
var selectedTask = `(t.status = ANY($1) OR ($7 AND ` + laneAwaiting + `)) AND ($2 = '' OR t.project = $2)
	AND t.deleted_at IS NULL AND ` + listedTask + `
	AND NOT ($4 AND EXISTS (SELECT 1 FROM project_marks m WHERE m.project = t.project AND m.archived))
	AND NOT ($5 AND ` + notActionable + `)`

// tasksQuery is Tasks' read, in one snapshot: each lane's count of the
// selected tasks (a GROUP BY), then, per lane, its $3 most recently
// changed ones, a status lane's read in order from tasks_lane_order, the
// approval lane's from the proposals and, with $8, the unapproved plans,
// with $9, the blocked lane's, and, with $11, the planning lane's;
// taskViewColumns, the awaitingApproval EXISTS included, are computed
// for those rows alone. The approval lane wins over the planning one,
// which wins over the blocked one.
var tasksQuery = `WITH proposed AS MATERIALIZED (
		SELECT subtask FROM agent_subtasks WHERE state = 'proposed' AND subtask IS NOT NULL
	), blocked AS MATERIALIZED (
		SELECT DISTINCT b_r.task_id FROM task_relations b_r JOIN tasks b_t ON b_t.id = b_r.other_id
		WHERE $9 AND b_r.kind = 'blocked_by' AND b_t.status NOT IN ('done', 'wont_do')
	), planned AS MATERIALIZED (
		SELECT task_id FROM task_planning WHERE $11 AND state IN (` + pendingPlanningStates + `)
	), totals AS (
		SELECT CASE WHEN $6 AND ` + laneAwaiting + ` THEN ''
			WHEN ` + lanePlanning + ` THEN '` + planningLaneKey + `'
			WHEN ` + laneBlocked + ` THEN '` + blockedLaneKey + `'
			ELSE t.status END AS lane, count(*) AS total
		FROM tasks t WHERE ` + selectedTask + ` GROUP BY 1
	)
	SELECT l.total, ` + taskViewColumns + `
	FROM totals l CROSS JOIN LATERAL (
		(SELECT t.id, t.updated_at FROM tasks t
			WHERE t.status = l.lane AND NOT ($6 AND ` + laneAwaiting + `) AND NOT ` + lanePlanning + `
				AND NOT ` + laneBlocked + ` AND ` + selectedTask + `
			ORDER BY t.updated_at DESC, t.id DESC LIMIT $3)
		UNION ALL
		(SELECT t.id, t.updated_at FROM (SELECT subtask AS id FROM proposed
				UNION SELECT task_id FROM task_plans WHERE $8 AND approved_revision IS NULL) a
			JOIN tasks t ON t.id = a.id
			WHERE l.lane = '' AND ` + laneAwaiting + ` AND ` + selectedTask + `
			ORDER BY t.updated_at DESC, t.id DESC LIMIT $3)
		UNION ALL
		(SELECT t.id, t.updated_at FROM tasks t
			WHERE l.lane = '` + blockedLaneKey + `' AND ` + laneBlocked + ` AND NOT ($6 AND ` + laneAwaiting + `)
				AND NOT ` + lanePlanning + ` AND ` + selectedTask + `
			ORDER BY t.updated_at DESC, t.id DESC LIMIT $3)
		UNION ALL
		(SELECT t.id, t.updated_at FROM planned p JOIN tasks t ON t.id = p.task_id
			WHERE l.lane = '` + planningLaneKey + `' AND ` + lanePlanning + ` AND NOT ($6 AND ` + laneAwaiting + `)
				AND ` + selectedTask + `
			ORDER BY t.updated_at DESC, t.id DESC LIMIT $3)
	) r JOIN tasks t ON t.id = r.id
	ORDER BY t.status, t.updated_at DESC, t.id DESC`

// listedTask excludes internal orchestration records from task and project
// lists. Their direct pages and relations remain readable.
const listedTask = notChatT + ` AND (t.create_key IS NULL OR t.create_key NOT LIKE '` + AlertCreateKind + `:%')`

// RelatedViews reads every task related to Gordon task id, from both
// sides of the stored relations, ordered by kind and then id (the
// relations TaskRelationsOf reads, with their ids and times).
func (s *Store) RelatedViews(ctx context.Context, id int64) ([]RelatedView, error) {
	rows, err := s.pool.Query(ctx, `SELECT r.kind, `+taskViewColumns+`
		FROM (
			SELECT CASE kind WHEN 'parent' THEN 'parent' WHEN 'blocked_by' THEN 'blocked_by' ELSE 'related' END AS kind,
				other_id AS id
			FROM task_relations WHERE task_id = $1
			UNION ALL
			SELECT CASE kind WHEN 'parent' THEN 'subtask' WHEN 'blocked_by' THEN 'blocking' ELSE 'related' END,
				task_id
			FROM task_relations WHERE other_id = $1
		) r JOIN tasks t ON t.id = r.id
		ORDER BY r.kind, t.id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RelatedView, error) {
		var kind string
		v, err := scanTaskView(r, &kind)
		return RelatedView{Kind: RelatedKind(kind), Task: v}, err
	})
}

// BlockedByAmong reads the blocked-by relations between two of the
// Gordon task ids, ordered.
func (s *Store) BlockedByAmong(ctx context.Context, ids []int64) ([]BlockedByEdge, error) {
	rows, err := s.pool.Query(ctx, `SELECT task_id, other_id FROM task_relations
		WHERE kind = 'blocked_by' AND task_id = ANY($1) AND other_id = ANY($1)
		ORDER BY task_id, other_id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (BlockedByEdge, error) {
		var e BlockedByEdge
		err := r.Scan(&e.Task, &e.BlockedBy)
		return e, err
	})
}

// FirstParents reads the parent of each of the Gordon task ids that has
// one (the lowest id when it has several), ordered by task id.
func (s *Store) FirstParents(ctx context.Context, ids []int64) ([]ParentView, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (r.task_id) r.task_id, `+taskViewColumns+`
		FROM task_relations r JOIN tasks t ON t.id = r.other_id
		WHERE r.kind = 'parent' AND r.task_id = ANY($1)
		ORDER BY r.task_id, r.other_id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ParentView, error) {
		var p ParentView
		v, err := scanTaskView(r, &p.Task)
		p.Parent = v
		return p, err
	})
}

// BlockerView is the open task blocking one of the Gordon ids FirstOpenBlockers
// reads: Task is the blocked task's Gordon id.
type BlockerView struct {
	Task    int64
	Blocker TaskView
}

// FirstOpenBlockers reads the open blocker (neither done nor won't do) of
// each of the Gordon task ids that has one (the lowest id when it has
// several), ordered by task id: the board's Queued column's exact wait
// reason, the only one a blocked-by relation leaves Gordon to show (a
// capacity hold is never recorded on the task row).
func (s *Store) FirstOpenBlockers(ctx context.Context, ids []int64) ([]BlockerView, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT ON (r.task_id) r.task_id, `+taskViewColumns+`
		FROM task_relations r JOIN tasks t ON t.id = r.other_id
		WHERE r.kind = 'blocked_by' AND r.task_id = ANY($1) AND t.status NOT IN ('done', 'wont_do')
		ORDER BY r.task_id, r.other_id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (BlockerView, error) {
		var b BlockerView
		v, err := scanTaskView(r, &b.Task)
		b.Blocker = v
		return b, err
	})
}

// TaskPullRequests reads every agent pull request linked to Gordon task
// id, with its recorded merge commit, the highest number first; TaskID
// is id.
func (s *Store) TaskPullRequests(ctx context.Context, id int64) ([]PRLink, error) {
	rows, err := s.pool.Query(ctx, taskPullRequestsQuery, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanPRLink)
}

// PullRequestsOf reads every agent pull request linked to the tasks of
// Gordon ids, with its recorded merge commit, by Gordon id (TaskID),
// then each task's highest number first.
func (s *Store) PullRequestsOf(ctx context.Context, ids []int64) ([]PRLink, error) {
	rows, err := s.pool.Query(ctx, pullRequestsOfQuery, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanPRLink)
}

// taskPullRequestsQuery is TaskPullRequests' read, by
// task_pull_requests_task.
const taskPullRequestsQuery = `SELECT p.repository, p.number, p.task_key, coalesce(m.merge_sha, '')
	FROM task_pull_requests p LEFT JOIN pull_request_merges m USING (repository, number)
	WHERE p.task_key = $1 ORDER BY p.number DESC, p.repository`

// pullRequestsOfQuery is PullRequestsOf's read, by
// task_pull_requests_task.
const pullRequestsOfQuery = `SELECT p.repository, p.number, t.id, coalesce(m.merge_sha, '')
	FROM tasks t JOIN task_pull_requests p ON p.task_key = t.id
		LEFT JOIN pull_request_merges m USING (repository, number)
	WHERE t.id = ANY($1) ORDER BY t.id, p.number DESC, p.repository`

// scanPRLink scans a PRLink's repository, number, task and merge commit.
func scanPRLink(r pgx.CollectableRow) (PRLink, error) {
	var l PRLink
	err := r.Scan(&l.Repository, &l.Number, &l.TaskID, &l.MergeSHA)
	return l, err
}

// taskProjectsQuery is TaskProjects' read, a walk over tasks_project:
// each step reads the first listed task of the next project in index
// order, so it reads about one entry per project, not every task.
const taskProjectsQuery = `WITH RECURSIVE p(project) AS (
		(SELECT t.project FROM tasks t WHERE ` + listedTask + ` ORDER BY t.project LIMIT 1)
		UNION ALL
		SELECT (SELECT t.project FROM tasks t WHERE t.project > p.project AND ` + listedTask + `
			ORDER BY t.project LIMIT 1)
		FROM p WHERE p.project IS NOT NULL)
	SELECT project FROM p WHERE project IS NOT NULL`

// TaskProjects reads the projects that have listed tasks, ordered.
func (s *Store) TaskProjects(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, taskProjectsQuery)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// MessageKinds are the transcript kinds a person or an agent wrote: what
// LastMessages reads as a task's last message.
var MessageKinds = []TranscriptKind{KindOwnerMessage, KindAgentReply, KindComment}

// TaskMessage is a task's last message: Task is its Gordon id.
type TaskMessage struct {
	Task  int64
	Entry TranscriptRecord
}

// LastMessages reads the last transcript entry (transcriptOrder) of a MessageKinds kind
// of each of the Gordon task ids that has one, ordered by task id.
func (s *Store) LastMessages(ctx context.Context, ids []int64) ([]TaskMessage, error) {
	kinds := make([]string, len(MessageKinds))
	for i, k := range MessageKinds {
		kinds[i] = string(k)
	}
	rows, err := s.pool.Query(ctx, `SELECT t.id, `+transcriptColumns+`
		FROM tasks t CROSS JOIN LATERAL (
			SELECT * FROM transcript_entries e
			WHERE e.task_key = t.id AND e.kind = ANY($2)
			ORDER BY `+transcriptOrderDesc("e.")+` LIMIT 1
		) e `+reviewJoin+`
		WHERE t.id = ANY($1)
		ORDER BY t.id`, ids, kinds)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TaskMessage, error) {
		var m TaskMessage
		var source, kind, review string
		err := r.Scan(&m.Task, &m.Entry.ID, &m.Entry.At, &source, &kind, &m.Entry.Author, &m.Entry.Detail,
			&m.Entry.Ref, &m.Entry.Body, &m.Entry.Key, &review)
		m.Entry.Source, m.Entry.Kind = TranscriptSource(source), TranscriptKind(kind)
		m.Entry.Reviewer = Reviewer(review)
		return m, err
	})
}
