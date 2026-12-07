package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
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

// TaskIDs reads the Gordon id of a Vikunja task's row; pgx.ErrNoRows
// when it has none.
type TaskIDs interface {
	TaskByVikunjaID(ctx context.Context, vikunjaID int64) (int64, store.TaskRow, error)
}

// MayLink is whether a notice of Vikunja task vikunjaID can carry a
// link at all, known without a read: a base and a task.
func (l Links) MayLink(vikunjaID int64) bool {
	return l.Web != "" && vikunjaID != 0
}

// TaskPage is the page of Vikunja task vikunjaID: "" without a base, a
// task (0) or its row; a failed read is returned, to be retried.
func (l Links) TaskPage(ctx context.Context, vikunjaID int64) (string, error) {
	if !l.MayLink(vikunjaID) {
		return "", nil
	}
	id, _, err := l.Tasks.TaskByVikunjaID(ctx, vikunjaID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("reading the task row: %w", err)
	}
	return strings.TrimRight(l.Web, "/") + taskPages + strconv.FormatInt(id, 10), nil
}
