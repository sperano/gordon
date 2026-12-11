package store

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/run"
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
	// Archived is a task the Vikunja import archived: read-only.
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
	// Priority is the owner's priority of the task (PriorityNone for none).
	Priority TaskPriority
}

// RelatedView is a task related to another, and how (RelatedKind).
type RelatedView struct {
	Kind RelatedKind
	Task TaskView
}

// RunView is the current generation of a task's run.
type RunView struct {
	Name       string
	Family     string
	Variant    string
	State      string
	Phase      string
	Generation int
	CreatedAt  time.Time
	UpdatedAt  time.Time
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
}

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
const taskViewColumns = `t.id, coalesce(t.vikunja_id, 0), t.task_key, t.project, t.title, t.status, t.mode, coalesce(t.agent, ''),
	coalesce(t.effort, ''), t.flag_local, t.flag_manual_steps, t.flag_fix_suggestions, coalesce(t.cores, ''),
	coalesce(t.memory, ''), t.flag_auto_merge, t.created_at, t.updated_at,
	t.archived_at IS NOT NULL, t.deleted_at IS NOT NULL,
	CASE WHEN t.snoozed_until > now() THEN t.snoozed_until END, t.snoozed_for_blockers, ` + openBlockers + `,
	coalesce(t.priority, '')`

// openBlockers is SQL counting the open tasks blocking task t: neither
// done nor won't do.
const openBlockers = `(SELECT count(*) FROM task_relations ob_r JOIN tasks ob_t ON ob_t.id = ob_r.other_id
	WHERE ob_r.task_id = t.id AND ob_r.kind = 'blocked_by' AND ob_t.status NOT IN ('done', 'wont_do'))`

// notActionable is SQL true for a task t the owner cannot act on yet
// (TaskQuery.Actionable).
const notActionable = `(coalesce(t.snoozed_until > now(), false) OR t.snoozed_for_blockers
	OR (t.status = 'waiting_on_you' AND ` + openBlockers + ` > 0))`

// scanTaskView scans taskViewColumns after the leading destinations.
func scanTaskView(row pgx.Row, leading ...any) (TaskView, error) {
	var v TaskView
	var status, mode, priority string
	dest := append(leading, &v.ID, &v.Row.VikunjaID, &v.Row.Key, &v.Row.Project, &v.Row.Title, &status, &mode,
		&v.Row.Agent, &v.Row.Effort, &v.Row.Local, &v.Row.ManualSteps, &v.Row.FixSuggestions, &v.Row.Cores,
		&v.Row.Memory, &v.Row.AutoMerge, &v.CreatedAt,
		&v.UpdatedAt, &v.Archived, &v.Deleted, &v.Snooze.Until, &v.Snooze.ForBlockers, &v.OpenBlockers, &priority)
	err := row.Scan(dest...)
	v.Row.Status, v.Row.Mode, v.Priority = TaskStatus(status), TaskMode(mode), TaskPriority(priority)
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

// Tasks reads the tasks q selects, but the deleted ones, each status's most recently changed
// first (then the highest id), and how many tasks each status has in
// all; a status without tasks has no count.
func (s *Store) Tasks(ctx context.Context, q TaskQuery) ([]TaskView, map[TaskStatus]int, error) {
	statuses := make([]string, len(q.Statuses))
	for i, st := range q.Statuses {
		statuses[i] = string(st)
	}
	rows, err := s.pool.Query(ctx, `SELECT total, `+taskViewColumns+` FROM (
			SELECT t.*, count(*) OVER (PARTITION BY t.status) AS total,
				row_number() OVER (PARTITION BY t.status ORDER BY t.updated_at DESC, t.id DESC) AS rank
			FROM tasks t WHERE t.status = ANY($1) AND ($2 = '' OR t.project = $2) AND t.deleted_at IS NULL
				AND NOT ($4 AND EXISTS (SELECT 1 FROM project_marks m WHERE m.project = t.project AND m.archived))
				AND NOT ($5 AND `+notActionable+`)
		) t WHERE t.rank <= $3
		ORDER BY t.status, t.updated_at DESC, t.id DESC`, statuses, q.Project, q.Limit, q.HideArchived, q.Actionable)
	if err != nil {
		return nil, nil, err
	}
	totals := map[TaskStatus]int{}
	views, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TaskView, error) {
		var total int
		v, err := scanTaskView(r, &total)
		totals[v.Row.Status] = total
		return v, err
	})
	return views, totals, err
}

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

// TaskRuns reads the runs of a Vikunja task (runs.identity's task_id),
// the most recently created first.
func (s *Store) TaskRuns(ctx context.Context, vikunjaID int64) ([]RunView, error) {
	rows, err := s.pool.Query(ctx, `SELECT name, family, coalesce(identity->>'variant', ''), state, phase,
			generation, created_at, updated_at
		FROM runs WHERE identity->>'task_id' = $1
		ORDER BY created_at DESC, name`, strconv.FormatInt(vikunjaID, 10))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunView, error) {
		var v RunView
		err := r.Scan(&v.Name, &v.Family, &v.Variant, &v.State, &v.Phase, &v.Generation, &v.CreatedAt, &v.UpdatedAt)
		v.Family = string(run.ParseFamily(v.Family))
		return v, err
	})
}

// TaskPullRequests reads every agent pull request linked to a Vikunja
// task, the highest number first.
func (s *Store) TaskPullRequests(ctx context.Context, vikunjaID int64) ([]PRLink, error) {
	return s.PullRequestsOf(ctx, []int64{vikunjaID})
}

// PullRequestsOf reads every agent pull request linked to the Vikunja
// tasks ids, with its recorded merge commit, by task id, then each
// task's highest number first.
func (s *Store) PullRequestsOf(ctx context.Context, ids []int64) ([]PRLink, error) {
	rows, err := s.pool.Query(ctx, `SELECT p.repository, p.number, p.vikunja_id, coalesce(m.merge_sha, '')
		FROM task_pull_requests p LEFT JOIN pull_request_merges m USING (repository, number)
		WHERE p.vikunja_id = ANY($1) ORDER BY p.vikunja_id, p.number DESC, p.repository`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (PRLink, error) {
		var l PRLink
		err := r.Scan(&l.Repository, &l.Number, &l.TaskID, &l.MergeSHA)
		return l, err
	})
}

// TaskProjects reads the projects that have tasks, ordered.
func (s *Store) TaskProjects(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT project FROM tasks ORDER BY project`)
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
			WHERE e.vikunja_id = t.task_key AND e.kind = ANY($2)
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
