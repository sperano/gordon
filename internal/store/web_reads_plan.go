package store

import "github.com/sperano/gordon/internal/route"

// planAwaitingApproval is SQL true for a task t whose plan waits for the
// owner's go: a do task neither closed nor started (the statuses
// approve-plan refuses: queued, running, review, ready to merge), with a
// plan no revision of which is approved, and no planning request under
// way (while its Session revises the plan, the plan waits for the
// Session, not the owner).
const planAwaitingApproval = `(t.mode = 'do'
	AND t.status NOT IN ('done', 'wont_do', 'queued', 'running', 'review', 'ready_to_merge')
	AND EXISTS (SELECT 1 FROM task_plans pa_p WHERE pa_p.task_id = t.id AND pa_p.approved_revision IS NULL)
	AND NOT EXISTS (SELECT 1 FROM task_planning pa_r WHERE pa_r.task_id = t.id
		AND pa_r.state IN ('` + route.PlanningWaiting + `', '` + route.PlanningActive + `')))`
