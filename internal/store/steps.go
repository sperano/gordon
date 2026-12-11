package store

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/route"
)

// KindStep is a post-merge step's event on its task's transcript: its
// declaration (detail declared, body the steps) or its run's end (detail
// the phase, ref the run, body its log).
const KindStep TranscriptKind = "step"

// StepDeclared is a step entry's detail for a declaration.
const StepDeclared = "declared"

// stepsLock serializes a task's step writes (a declaration, a binding),
// apart from Gordon's single-key advisory locks.
const stepsLock = `SELECT pg_advisory_xact_lock(hashtext('gordon/steps'), hashint8($1))`

// DeclareSteps replaces the steps declared for the task's next merge with
// steps (none clears them) and records the declaration on its
// transcript, by declaredBy. Steps already bound to a merge stay. It
// locks the task row, then the task's transcript lock, then its steps
// lock: the order a merge-close decision takes them in (CompleteWith's
// status change, its transcript, then bindSteps).
func (s *Store) DeclareSteps(ctx context.Context, task int64, declaredBy string, steps []profile.Step) error {
	return s.declareSteps(ctx, task, declaredBy, steps, false)
}

// ErrStepsDeclaredByOther refuses DeclareOwnSteps on a task whose next
// merge has steps another declarer declared.
var ErrStepsDeclaredByOther = errors.New("steps declared by another declarer")

// DeclareOwnSteps is DeclareSteps, refused with ErrStepsDeclaredByOther
// when steps are declared for the task's next merge by anyone but
// declaredBy: the workstation identity reaches every task, so it may
// declare steps where none are, or replace its own, never wipe the
// task agent's.
func (s *Store) DeclareOwnSteps(ctx context.Context, task int64, declaredBy string, steps []profile.Step) error {
	return s.declareSteps(ctx, task, declaredBy, steps, true)
}

func (s *Store) declareSteps(ctx context.Context, task int64, declaredBy string, steps []profile.Step, own bool) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM tasks WHERE vikunja_id = $1 FOR NO KEY UPDATE`, task); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT transcript_lock($1)`, task); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, stepsLock, task); err != nil {
			return err
		}
		if own {
			if err := refuseOthersSteps(ctx, tx, task, declaredBy); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM post_merge_steps WHERE vikunja_id = $1 AND merge_sha IS NULL`,
			task); err != nil {
			return err
		}
		lines, err := insertSteps(ctx, tx, task, declaredBy, steps)
		if err != nil {
			return err
		}
		if err := markManualSteps(ctx, tx, task); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO transcript_entries (vikunja_id, source, kind, author, detail, body)
			VALUES ($1, $2, $3, $4, $5, $6)`, task, string(SourceGordon), string(KindStep), declaredBy,
			StepDeclared, strings.Join(lines, "\n"))
		return err
	})
}

// refuseOthersSteps answers ErrStepsDeclaredByOther when the task's next
// merge has a step declared by anyone but declaredBy.
func refuseOthersSteps(ctx context.Context, tx pgx.Tx, task int64, declaredBy string) error {
	var others bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_merge_steps
		WHERE vikunja_id = $1 AND merge_sha IS NULL AND declared_by <> $2)`, task, declaredBy).Scan(&others); err != nil {
		return err
	}
	if others {
		return ErrStepsDeclaredByOther
	}
	return nil
}

// insertSteps stores steps, in order, as the task's next merge's, and
// returns their transcript lines.
func insertSteps(ctx context.Context, tx pgx.Tx, task int64, declaredBy string, steps []profile.Step) ([]string, error) {
	lines := make([]string, len(steps))
	for i, st := range steps {
		args := st.Args
		if args == nil {
			args = []string{}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO post_merge_steps
			(vikunja_id, position, recipe, args, after_argocd_app, declared_by)
			VALUES ($1, $2, $3, $4, $5, $6)`, task, i+1, st.Recipe, args, st.AfterApp, declaredBy); err != nil {
			return nil, err
		}
		lines[i] = StepLine(st)
	}
	return lines, nil
}

// StepLine is a step as the transcript lists it: its command line, and
// the ArgoCD Application it waits for.
func StepLine(st profile.Step) string {
	line := strings.Join(append([]string{"just", st.Recipe}, st.Args...), " ")
	if st.AfterApp != "" {
		line += " (after ArgoCD synced " + st.AfterApp + ")"
	}
	return line
}

// TaskSteps reads a task's post-merge steps: those declared for its next
// merge and those of its latest merge, with each one's latest run.
func (s *Store) TaskSteps(ctx context.Context, task int64) (route.Steps, error) {
	var out route.Steps
	rows, err := s.pool.Query(ctx, `SELECT recipe, args, after_argocd_app FROM post_merge_steps
		WHERE vikunja_id = $1 AND merge_sha IS NULL ORDER BY position`, task)
	if err != nil {
		return out, err
	}
	out.Declared, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (profile.Step, error) {
		var st profile.Step
		err := r.Scan(&st.Recipe, &st.Args, &st.AfterApp)
		return st, err
	})
	if err != nil {
		return out, err
	}
	out.Merge, err = latestMerge(ctx, s.pool, task)
	return out, err
}

// latestMerge reads the steps of the task's latest merge, nil when none
// was bound.
func latestMerge(ctx context.Context, q querier, task int64) (*route.StepsMerge, error) {
	rows, err := q.Query(ctx, `SELECT s.merge_sha, s.repository, s.pr_number, s.position, s.recipe, s.args,
			s.after_argocd_app, coalesce(r.name, ''), coalesce(r.attempt, 0), coalesce(r.state, ''),
			coalesce(r.phase, '')
		FROM post_merge_steps s
		LEFT JOIN LATERAL post_merge_step_run(s.vikunja_id, s.merge_sha, s.position) r ON r.name IS NOT NULL
		WHERE s.vikunja_id = $1 AND s.merge_sha IS NOT NULL
			AND s.bound_at = (SELECT max(bound_at) FROM post_merge_steps WHERE vikunja_id = $1)
		ORDER BY s.position`, task)
	if err != nil {
		return nil, err
	}
	var m *route.StepsMerge
	_, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (struct{}, error) {
		var sha, repo, state string
		var pr int
		var st route.BoundStep
		err := r.Scan(&sha, &repo, &pr, &st.Position, &st.Recipe, &st.Args, &st.AfterApp, &st.Run.Name,
			&st.Run.Attempt, &state, &st.Run.Phase)
		if m == nil {
			m = &route.StepsMerge{SHA: sha, Repository: repo, PR: pr}
		}
		st.Run.Finished = state == runFinished
		m.Steps = append(m.Steps, st)
		return struct{}{}, err
	})
	return m, err
}

// bindSteps binds the task's declared steps to the merge b names, in the
// decision's transaction; nil binds nothing. A merge already bound (a
// redelivered merge-close) binds nothing more.
func bindSteps(ctx context.Context, tx pgx.Tx, b *route.StepBinding) error {
	if b == nil {
		return nil
	}
	if _, err := tx.Exec(ctx, stepsLock, b.TaskID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE post_merge_steps SET merge_sha = $2, repository = $3, pr_number = $4,
			bound_at = now()
		WHERE vikunja_id = $1 AND merge_sha IS NULL
			AND NOT EXISTS (SELECT 1 FROM post_merge_steps WHERE vikunja_id = $1 AND merge_sha = $2)`,
		b.TaskID, b.SHA, b.Repository, b.PR)
	return err
}

// markManualSteps sets the manual-steps flag of the task's row when it is
// open with post-merge steps left, so a status read sees a declaration
// without waiting for the task sync (a binding only binds declared
// steps, which already set it). It never clears the flag: the row
// does not keep the Vikunja label the flag also stands for, so steps
// cleared or done drop it at the next task sync (upsertTasks).
func markManualSteps(ctx context.Context, tx pgx.Tx, task int64) error {
	_, err := tx.Exec(ctx, `UPDATE tasks SET flag_manual_steps = true, updated_at = now()
		WHERE vikunja_id = $1 AND NOT flag_manual_steps AND status NOT IN ('done', 'wont_do')
			AND post_merge_steps_pending(vikunja_id)`, task)
	return err
}

// StepLog is a step run's end: its log on the task's transcript, and the
// task's decision it asks for.
type StepLog struct {
	Task, Project int64
	// Run is the step's run name; Phase its Kelos phase.
	Run, Phase string
	// Log is the runner's output.
	Log string
}

// stepRequeuePrefix starts the requeue of a step run's end, so each
// run's end queues one decision of its task.
const stepRequeuePrefix = "step/"

// RecordStepLog records a step run's end, once per run: its log on the
// task's transcript and a synthetic update of the task, whose decision
// runs the next step or announces the failure or the end.
func (s *Store) RecordStepLog(ctx context.Context, l StepLog) error {
	d, err := TaskUpdate(l.Task, l.Project, event.Synthetic{Requeue: stepRequeuePrefix + l.Run})
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		line, err := runStepLine(ctx, tx, l.Run)
		if err != nil {
			return err
		}
		e := withoutNUL(TranscriptEntry{Source: SourceGordon, Kind: KindStep, Detail: l.Phase, Ref: l.Run,
			Body: line + "\n\n" + l.Log})
		if _, err := tx.Exec(ctx, `SELECT transcript_lock($1)`, l.Task); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO transcript_entries (vikunja_id, source, kind, detail, ref, body, key)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT (key) DO NOTHING`, l.Task, string(e.Source),
			string(e.Kind), e.Detail, e.Ref, e.Body, stepRequeuePrefix+l.Run); err != nil {
			return err
		}
		_, err = enqueue(ctx, tx, []Delivery{d})
		return err
	})
}

// runStepLine is the command line of a step run's step, "" when its step
// is gone.
func runStepLine(ctx context.Context, tx pgx.Tx, name string) (string, error) {
	var st profile.Step
	err := tx.QueryRow(ctx, `SELECT s.recipe, s.args, s.after_argocd_app
		FROM runs r JOIN post_merge_steps s ON s.vikunja_id = (r.identity->>'task_id')::bigint
			AND s.merge_sha = r.identity->>'head_sha' AND s.position = (r.identity->>'step')::integer
		WHERE r.name = $1`, name).Scan(&st.Recipe, &st.Args, &st.AfterApp)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return StepLine(st), nil
}

// StepTask is an open task whose next post-merge step waits for an
// ArgoCD sync, and its project.
type StepTask struct {
	Task    int64
	Project string
}

// PendingStepTasks lists up to limit open tasks, by Vikunja id, whose
// latest merge's next step (its first that did not succeed) names an
// ArgoCD Application and has not run yet: the only ones a sync can move
// on. A task whose next step runs, or failed and waits for the owner's
// go, takes no room in the window.
func (s *Store) PendingStepTasks(ctx context.Context, limit int) ([]StepTask, error) {
	rows, err := s.pool.Query(ctx, `SELECT t.vikunja_id, t.project
		FROM tasks t
		JOIN LATERAL (
			SELECT s.merge_sha, s.position, s.after_argocd_app FROM post_merge_steps s
			WHERE s.vikunja_id = t.vikunja_id AND s.merge_sha IS NOT NULL
				AND s.bound_at = (SELECT max(bound_at) FROM post_merge_steps WHERE vikunja_id = t.vikunja_id)
				AND coalesce((post_merge_step_run(s.vikunja_id, s.merge_sha, s.position)).phase, '') <> 'Succeeded'
			ORDER BY s.position LIMIT 1) n ON true
		WHERE t.status NOT IN ('done', 'wont_do') AND n.after_argocd_app <> ''
			AND (post_merge_step_run(t.vikunja_id, n.merge_sha, n.position)).name IS NULL
		ORDER BY t.vikunja_id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StepTask, error) {
		var t StepTask
		err := r.Scan(&t.Task, &t.Project)
		return t, err
	})
}
