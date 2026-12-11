package dispatch

import (
	"context"
	"encoding/json"
)

// GordonOnly tells a task key of a Gordon-only task (store.Store.IsGordonOnly).
type GordonOnly interface {
	IsGordonOnly(ctx context.Context, key int64) (bool, error)
}

// noComments is the comments of a task that has no Vikunja task.
var noComments = json.RawMessage("[]")

// KeyedComments reads a task's Vikunja comments by its task key: a
// Gordon-only task has none, and Vikunja is not asked for a task of its
// Gordon id (a Vikunja task of that id would be another task).
type KeyedComments struct {
	Vikunja CommentReader
	Gordon  GordonOnly
}

// Comments reads the comments of the task keyed taskID.
func (k KeyedComments) Comments(ctx context.Context, taskID int64, maxBytes int) (json.RawMessage, error) {
	only, err := k.Gordon.IsGordonOnly(ctx, taskID)
	switch {
	case err != nil:
		return nil, err
	case only:
		return noComments, nil
	}
	return k.Vikunja.Comments(ctx, taskID, maxBytes)
}
