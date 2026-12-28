package mcp

import (
	"context"
	"errors"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// copyAttachmentsProperty is the copy_attachments of create_task and of
// a create_subtasks item.
var copyAttachmentsProperty = map[string]any{"type": "array", "uniqueItems": true,
	"maxItems": event.MaxNewTaskAttachments,
	"description": "Attachment ids (list_attachments' id) of your task or of tasks directly related to it " +
		"(any task for an ask token), copied, content included, into the new task's attachments once Gordon creates it.",
	"items": map[string]any{"type": "integer", "minimum": 1}}

// errCopyOutOfScope refuses an attachment the token does not read, the
// same whether or not it exists, so the answer tells nothing about
// other tasks' attachments.
const errCopyOutOfScope = "attachment %d is neither your task's nor a directly related task's"

// errCopyTaskless refuses copy_attachments on a workstation create_task
// without task_id: no task scopes the attachments it may copy.
const errCopyTaskless = "copy_attachments needs task_id: it copies attachments of that task or of tasks " +
	"directly related to it"

// checkCopies refuses an attachment of ids the agent of own may not copy:
// one attached to neither own nor a task directly related to it (any
// task for an ask), or one without stored content.
func (s *Server) checkCopies(ctx context.Context, own int64, ids []int64) *toolError {
	if len(ids) == 0 {
		return nil
	}
	scope, err := s.copyScope(ctx, own)
	if err != nil {
		return err
	}
	for _, id := range ids {
		task, a, serr := s.reads.Store.AttachmentOwner(ctx, id)
		switch {
		case errors.Is(serr, store.ErrNoAttachment):
			return fail(ResultRefused, errCopyOutOfScope, id)
		case serr != nil:
			return s.unavailable("attachment", serr)
		case scope != nil && !scope[task]:
			return fail(ResultRefused, errCopyOutOfScope, id)
		case a.Missing != "":
			return fail(ResultNotFound, "attachment %d has no stored content: %s", id, a.Missing)
		}
	}
	return nil
}

// copyScope is the Gordon ids of the tasks whose attachments the agent
// of own copies: own and the tasks directly related to it; nil for an
// ask, which reads every task.
func (s *Server) copyScope(ctx context.Context, own int64) (map[int64]bool, *toolError) {
	if readsAnyTask(ctx) {
		return nil, nil
	}
	related, err := s.reads.Store.TaskRelationsOf(ctx, own)
	if err != nil {
		return nil, s.unavailable("task relations", err)
	}
	scope := map[int64]bool{own: true}
	for _, r := range related {
		scope[r.ID] = true
	}
	return scope, nil
}

// subtaskCopies are the attachments every item of items copies.
func subtaskCopies(items []event.CommandNewSubtask) []int64 {
	var out []int64
	for _, it := range items {
		out = append(out, it.CopyAttachments...)
	}
	return out
}
