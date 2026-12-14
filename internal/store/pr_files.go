package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// RecordPullRequest records an agent pull request (its head branch names
// its task, which needs a Vikunja id: the table is keyed by it) as read
// fresh from GitHub: its head, its state and, read
// withFiles, its changed files (else the files last read stay). A merged
// pull request stays merged. When this read finds it merged or closed,
// the open pull requests of its task's siblings are queued a readiness
// decision, keyed by the closing pull request, so one held behind it
// moves on. Any other pull request records nothing.
func (s *Store) RecordPullRequest(ctx context.Context, pr event.PullRequest, withFiles bool) error {
	ref, ok := run.ParseBranch(pr.HeadRef)
	if !ok || pr.Repository == "" || pr.Number <= 0 {
		return nil
	}
	var files []string
	if withFiles {
		files = append([]string{}, pr.Files...)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		task, err := resolveTask(ctx, tx, ref)
		if err != nil || task == 0 {
			return err
		}
		var old *string
		var now string
		err = tx.QueryRow(ctx, `WITH prev AS (SELECT state FROM pull_request_files
				WHERE repository = $1 AND number = $2 FOR UPDATE)
			INSERT INTO pull_request_files (repository, number, vikunja_id, head_sha, files, state)
			VALUES ($1, $2, $3, $4, coalesce($5::text[], '{}'), $6)
			ON CONFLICT (repository, number) DO UPDATE SET vikunja_id = EXCLUDED.vikunja_id,
				head_sha = EXCLUDED.head_sha,
				files = CASE WHEN $5::text[] IS NULL THEN pull_request_files.files ELSE EXCLUDED.files END,
				state = CASE WHEN pull_request_files.state = 'merged' THEN 'merged' ELSE EXCLUDED.state END,
				updated_at = now()
			RETURNING (SELECT state FROM prev), state`,
			pr.Repository, pr.Number, task, pr.HeadSHA, files, route.PRStateOf(pr)).Scan(&old, &now)
		if err != nil || now == route.PRStateOpen || (old != nil && *old == now) {
			return err
		}
		return wakeSiblingPRs(ctx, tx, task, pr)
	})
}

// wakeSiblingPRs queues a readiness decision of each open pull request
// of a sibling of task (a subtask of one of its parents), keyed by the
// closed pull request: queued once per closing. The payload's head
// branch is the sibling's agent branch (runTaskKey): notification data
// only, the readiness read takes the fresh pull request by its number.
func wakeSiblingPRs(ctx context.Context, tx pgx.Tx, task int64, closed event.PullRequest) error {
	rows, err := tx.Query(ctx, `SELECT DISTINCT f.repository, f.number, f.vikunja_id, f.head_sha
		FROM pull_request_files f
		JOIN tasks c ON c.task_key = f.vikunja_id
		JOIN task_relations r ON r.task_id = c.id AND r.kind = 'parent'
		WHERE f.state = 'open' AND f.vikunja_id <> $1 AND r.other_id IN (
			SELECT pr.other_id FROM task_relations pr JOIN tasks me ON me.id = pr.task_id
			WHERE me.task_key = $1 AND pr.kind = 'parent')
		ORDER BY 1, 2`, task)
	if err != nil {
		return err
	}
	open, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (event.PullRequest, error) {
		var p event.PullRequest
		var id int64
		err := r.Scan(&p.Repository, &p.Number, &id, &p.HeadSHA)
		p.HeadRef, p.State = run.VikunjaRef(id).Branch(), "open"
		return p, err
	})
	if err != nil {
		return err
	}
	ds := make([]Delivery, 0, len(open))
	for _, p := range open {
		if err := siblingHead(ctx, tx, &p); err != nil {
			return err
		}
		guid := fmt.Sprintf("gordon-readiness/%s/%d/%s/after/%s/%d", p.Repository, p.Number, p.HeadSHA,
			closed.Repository, closed.Number)
		d, err := GitHubSynthetic(event.GitHubEventPullRequest, guid, event.PullRequestPayload(event.ActionReadiness, p))
		if err != nil {
			return err
		}
		ds = append(ds, d)
	}
	_, err = enqueue(ctx, tx, ds)
	return err
}

// Siblings reads, for the tasks ids (Vikunja ids), each one's row status
// ("" without a row), the tasks of ids blocking it, and its recorded
// pull requests; Index and Done are Vikunja's, left to the caller.
func (s *Store) Siblings(ctx context.Context, ids []int64) ([]route.Sibling, error) {
	byID := make(map[int64]*route.Sibling, len(ids))
	out := make([]route.Sibling, len(ids))
	for i, id := range ids {
		out[i].Task = id
		byID[id] = &out[i]
	}
	if err := s.siblingStatuses(ctx, ids, byID); err != nil {
		return nil, err
	}
	if err := s.siblingEdges(ctx, ids, byID); err != nil {
		return nil, err
	}
	return out, s.siblingPRs(ctx, ids, byID)
}

func (s *Store) siblingStatuses(ctx context.Context, ids []int64, byID map[int64]*route.Sibling) error {
	rows, err := s.pool.Query(ctx, `SELECT task_key, status FROM tasks WHERE task_key = ANY($1)`, ids)
	if err != nil {
		return err
	}
	var id int64
	var status string
	_, err = pgx.ForEachRow(rows, []any{&id, &status}, func() error {
		byID[id].Status = status
		return nil
	})
	return err
}

func (s *Store) siblingEdges(ctx context.Context, ids []int64, byID map[int64]*route.Sibling) error {
	rows, err := s.pool.Query(ctx, `SELECT c.task_key, b.task_key FROM task_relations r
		JOIN tasks c ON c.id = r.task_id JOIN tasks b ON b.id = r.other_id
		WHERE r.kind = 'blocked_by' AND c.task_key = ANY($1) AND b.task_key = ANY($1)
		ORDER BY 1, 2`, ids)
	if err != nil {
		return err
	}
	var task, blocker int64
	_, err = pgx.ForEachRow(rows, []any{&task, &blocker}, func() error {
		byID[task].BlockedBy = append(byID[task].BlockedBy, blocker)
		return nil
	})
	return err
}

func (s *Store) siblingPRs(ctx context.Context, ids []int64, byID map[int64]*route.Sibling) error {
	rows, err := s.pool.Query(ctx, `SELECT vikunja_id, repository, number, state, head_sha, files FROM pull_request_files
		WHERE vikunja_id = ANY($1) ORDER BY repository, number`, ids)
	if err != nil {
		return err
	}
	var id int64
	var pr route.SiblingPR
	_, err = pgx.ForEachRow(rows, []any{&id, &pr.Repository, &pr.Number, &pr.State, &pr.Head, &pr.Files}, func() error {
		byID[id].PRs = append(byID[id].PRs, pr)
		pr.Files = nil
		return nil
	})
	return err
}

// OpenPullRequestFiles is the web role's read of the files the open
// recorded pull requests of the tasks ids (Vikunja ids) change, by task,
// each once, sorted; a task without one is absent.
func (s *Store) OpenPullRequestFiles(ctx context.Context, ids []int64) (map[int64][]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT vikunja_id, array_agg(DISTINCT f ORDER BY f)
		FROM pull_request_files, unnest(files) AS f
		WHERE vikunja_id = ANY($1) AND state = 'open' GROUP BY vikunja_id`, ids)
	if err != nil {
		return nil, err
	}
	out := map[int64][]string{}
	var id int64
	var files []string
	_, err = pgx.ForEachRow(rows, []any{&id, &files}, func() error {
		out[id], files = files, nil
		return nil
	})
	return out, err
}

// siblingHead names p's head by the Gordon id its task's runs are
// branched by, when they are (runTaskKey: a row not keeping its
// kelos/vikunja-<id> branch); p's head names its Vikunja task.
func siblingHead(ctx context.Context, tx pgx.Tx, p *event.PullRequest) error {
	ref, _ := run.ParseBranch(p.HeadRef)
	key, ok, err := runTaskKey(ctx, tx, ref.ID)
	if ok && !key.VikunjaBranch {
		p.HeadRef = run.GordonRef(key.GordonID).Branch()
	}
	return err
}
