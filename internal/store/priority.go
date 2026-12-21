package store

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
)

// TaskPriority is the owner's priority of a task (v2 migration 0045's
// tasks.priority, its values renamed by 202612212030_task_priority_normal.sql);
// PriorityNone is a task without one.
type TaskPriority string

// The task priorities, lowest first.
const (
	PriorityNone   TaskPriority = ""
	PriorityLow    TaskPriority = "low"
	PriorityNormal TaskPriority = "normal"
	PriorityHigh   TaskPriority = "high"
	PriorityUrgent TaskPriority = "urgent"
)

// Priorities are the priorities a task takes, lowest first; PriorityNone
// is not one of them.
var Priorities = []TaskPriority{PriorityLow, PriorityNormal, PriorityHigh, PriorityUrgent}

// legacyPriorityMedium is normal's former name: the rows written before
// 202612212030_task_priority_normal.sql keep it, and the column still
// accepts it from a pod older than that migration during a rolling
// deployment.
const legacyPriorityMedium = "medium"

// storedPriority is the priority a tasks.priority value reads as ("" for
// NULL): the legacy medium reads as PriorityNormal.
func storedPriority(v string) TaskPriority {
	if v == legacyPriorityMedium {
		return PriorityNormal
	}
	return TaskPriority(v)
}

// ErrBadPriority refuses a priority that is none of Priorities.
var ErrBadPriority = errors.New("priority must be low, normal, high or urgent")

// setPriority sets task $1's priority to $2 (NULL for none) unless it is
// archived or already has it, and answers whether it is archived and
// whether the row changed. The update re-checks archived_at on the row
// it locks, so a task archived while it waits is left as it is.
const setPriority = `WITH t AS (SELECT id, archived_at IS NOT NULL AS archived FROM tasks WHERE id = $1),
	u AS (UPDATE tasks SET priority = $2, updated_at = now()
		FROM t WHERE tasks.id = t.id AND NOT t.archived AND tasks.archived_at IS NULL
			AND tasks.priority IS DISTINCT FROM $2
		RETURNING tasks.id)
	SELECT t.archived, EXISTS (SELECT 1 FROM u) FROM t`

// SetTaskPriority sets Gordon task id's priority to p (PriorityNone
// clears it) and reports whether it changed: ErrBadPriority for a
// priority none of Priorities, ErrNoTask when there is no such task,
// ErrTaskArchived for an archived one. The task sync never writes it
// afterwards.
func (s *Store) SetTaskPriority(ctx context.Context, id int64, p TaskPriority) (bool, error) {
	var value *string
	switch {
	case p != PriorityNone && !slices.Contains(Priorities, p):
		return false, ErrBadPriority
	case p != PriorityNone:
		v := string(p)
		value = &v
	}
	var archived, changed bool
	err := s.pool.QueryRow(ctx, setPriority, id, value).Scan(&archived, &changed)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, ErrNoTask
	case err != nil:
		return false, fmt.Errorf("setting task %d's priority: %w", id, err)
	case archived:
		return false, ErrTaskArchived
	}
	return changed, nil
}
