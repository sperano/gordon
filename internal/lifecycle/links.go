package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// Links make the private link a start, restart or failure notice
// carries: the task's page in Gordon's web app, <web>/tasks/<Gordon id>.
type Links struct {
	// Web is the web app's base URL, "" for no link.
	Web string
	// Tasks reads a Vikunja task's Gordon id.
	Tasks TaskIDs
}

// taskPages is the web app's path of the task pages, /tasks/{id}.
const taskPages = "/tasks/"

// vikunjaPages is the web app's prefix of a Vikunja task's page,
// /vikunja/tasks/{Vikunja id}: it opens the task's Gordon page without a
// read of its Gordon id.
const vikunjaPages = "/vikunja"

// TaskIDs reads the Gordon id of the task row with a task key (a
// Vikunja id, or the Gordon id of a Gordon-only task); pgx.ErrNoRows
// when there is none.
type TaskIDs interface {
	TaskByKey(ctx context.Context, key int64) (int64, store.TaskRow, error)
}

// MayLink is whether a notice of Vikunja task vikunjaID can carry a
// link at all, known without a read: a base and a task.
func (l Links) MayLink(vikunjaID int64) bool {
	return l.Web != "" && vikunjaID != 0
}

// TaskPage is the page of the task keyed vikunjaID (its task key: a
// Vikunja id, or a Gordon-only task's Gordon id): "" without a base, a
// task (0) or its row; a failed read is returned, to be retried.
func (l Links) TaskPage(ctx context.Context, vikunjaID int64) (string, error) {
	if !l.MayLink(vikunjaID) {
		return "", nil
	}
	id, _, err := l.Tasks.TaskByKey(ctx, vikunjaID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("reading the task row: %w", err)
	}
	return l.page(id), nil
}

// NoticeBase is the base a notice links a task under by its Vikunja id
// (notice.Chain's Web): the web app's Vikunja pages, or fallback (the
// Vikunja web URL) without a base.
func (l Links) NoticeBase(fallback string) string {
	if l.Web == "" {
		return fallback
	}
	return strings.TrimRight(l.Web, "/") + vikunjaPages
}

// page is the web app's page of Gordon task id.
func (l Links) page(id int64) string {
	return strings.TrimRight(l.Web, "/") + taskPages + strconv.FormatInt(id, 10)
}

// MayLinkRef is MayLink for the task ref names (a run's, run.TaskRef).
func (l Links) MayLinkRef(ref run.TaskRef) bool {
	return l.Web != "" && ref.ID != 0
}

// RefPage is the page of the task ref names: a Gordon ref's without a
// read, a Vikunja ref's as TaskPage; "" without a base or a task.
func (l Links) RefPage(ctx context.Context, ref run.TaskRef) (string, error) {
	switch {
	case !l.MayLinkRef(ref):
		return "", nil
	case ref.Gordon:
		return l.page(ref.ID), nil
	}
	return l.TaskPage(ctx, ref.ID)
}
