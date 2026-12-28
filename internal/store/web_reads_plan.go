package store

import (
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// planRunFamilies is run.TaskFamilies as a SQL list of string literals:
// the runs whose record makes approve-plan refuse a task as in progress.
const planRunFamilies = `'` + string(run.TaskImplement) + `', '` + string(run.TaskFollowUp) + `', '` +
	string(run.TaskWake) + `', '` + string(run.AlertTriage) + `'`

// planAwaitingApproval is SQL true for a task t whose plan waits for the
// owner's go: a do task neither closed nor started (what approve-plan
// refuses as in progress: the row queued, running, review or ready to
// merge, or a run of the task ever recorded), with a plan no revision of
// which is approved, and no planning request under way (while its
// Session revises the plan, the plan waits for the Session, not the
// owner).
const planAwaitingApproval = `(t.mode = 'do'
	AND t.status NOT IN ('done', 'wont_do', 'queued', 'running', 'review', 'ready_to_merge')
	AND NOT EXISTS (SELECT 1 FROM runs pa_run WHERE pa_run.identity->>'task_id' = t.id::text
		AND pa_run.family IN (` + planRunFamilies + `))
	AND EXISTS (SELECT 1 FROM task_plans pa_p WHERE pa_p.task_id = t.id AND pa_p.approved_revision IS NULL)
	AND NOT EXISTS (SELECT 1 FROM task_planning pa_r WHERE pa_r.task_id = t.id
		AND pa_r.state IN ('` + route.PlanningWaiting + `', '` + route.PlanningActive + `')))`
