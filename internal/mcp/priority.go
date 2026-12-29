package mcp

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// priorityProperty is the optional priority of a new task, as
// create_task, create_subtask and create_subtasks take it.
var priorityProperty = map[string]any{"type": "string", "enum": event.TaskPriorities,
	"description": "Priority, lowest first: low, normal, high, urgent (the scale of Gordon's web app). " +
		"Omitted: normal."}

// editPriorityProperty is edit_task's priority: a task always has one,
// so an edit sets one and never clears it.
var editPriorityProperty = map[string]any{"type": "string", "enum": event.TaskPriorities,
	"description": "Priority, lowest first: low, normal, high, urgent (the scale of Gordon's web app)."}

// priorityName is a task's priority as the read tools answer it:
// normal for a task with no row, whose priority is never read.
func priorityName(p store.TaskPriority) string {
	if p == "" {
		return event.PriorityNormal
	}
	return string(p)
}

// checkPriority refuses a new task's priority none of
// event.TaskPriorities ("" gives it normal).
func checkPriority(p string) *toolError {
	if p != "" && !slices.Contains(event.TaskPriorities, p) {
		return invalid("priority %q: must be one of %v", p, event.TaskPriorities)
	}
	return nil
}

// priorities reads the priority of each of ids; a task with no row is
// absent.
func (s *Server) priorities(ctx context.Context, ids []int64) (map[int64]store.TaskPriority, *toolError) {
	if len(ids) == 0 {
		return map[int64]store.TaskPriority{}, nil
	}
	out, err := s.reads.Store.TaskPriorities(ctx, ids)
	if err != nil {
		return nil, s.unavailable("task priorities", err)
	}
	return out, nil
}
