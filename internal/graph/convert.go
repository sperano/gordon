package graph

import (
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// Summary is the TaskSummary of a stored task: its status and mode as the
// schema's enums; an error for a value the schema lacks.
func Summary(v store.TaskView) (TaskSummary, error) {
	status := TaskStatus(enumName(string(v.Row.Status)))
	if !status.IsValid() {
		return TaskSummary{}, fmt.Errorf("task %d: unknown status %q", v.ID, v.Row.Status)
	}
	mode := modeEnum(string(v.Row.Mode))
	if !mode.IsValid() {
		return TaskSummary{}, fmt.Errorf("task %d: unknown mode %q", v.ID, v.Row.Mode)
	}
	origin, err := originOf(v)
	if err != nil {
		return TaskSummary{}, err
	}
	priority, err := priorityEnum(v.Priority)
	if err != nil {
		return TaskSummary{}, fmt.Errorf("task %d: %w", v.ID, err)
	}
	return TaskSummary{ID: ID(v.ID), VikunjaID: vikunjaID(v.Row.VikunjaID), Project: v.Row.Project, Title: v.Row.Title,
		Status: status, Mode: mode, Agent: optional(v.Row.Agent), Effort: optional(v.Row.Effort),
		Local: v.Row.Local, ManualSteps: v.Row.ManualSteps, FixSuggestions: v.Row.FixSuggestions, Origin: origin,
		Kind:      kindOf(v),
		AutoMerge: v.Row.AutoMerge, Archived: v.Archived, Deleted: v.Deleted, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, SnoozedUntil: v.Snooze.Until,
		SnoozedUntilUnblocked: v.Snooze.ForBlockers, OpenBlockers: v.OpenBlockers, Priority: priority,
		AwaitingApproval: v.AwaitingApproval}, nil
}

// originOf is v's origin as the schema's enum, nil for none and for the
// global chat task (its kind says it); an error for a value the schema
// lacks.
func originOf(v store.TaskView) (*TaskOrigin, error) {
	if v.Row.Origin == store.OriginNone || v.Row.Origin == store.OriginGlobalChat {
		return nil, nil
	}
	o := TaskOrigin(enumName(string(v.Row.Origin)))
	if !o.IsValid() {
		return nil, fmt.Errorf("task %d: unknown origin %q", v.ID, v.Row.Origin)
	}
	return &o, nil
}

// vikunjaID is a task's Vikunja id as the schema gives it: null for a
// task without a Vikunja task.
func vikunjaID(id int64) *int {
	if id == store.NoVikunjaID {
		return nil
	}
	n := int(id)
	return &n
}

// keyOf is the task key (store.TaskRow.Key) of the task the schema gives
// as Gordon id id and Vikunja id vikunja: its Vikunja id, or its Gordon
// id when it has none (a Gordon-only task).
func keyOf(id ID, vikunja *int) int64 {
	if vikunja == nil {
		return int64(id)
	}
	return int64(*vikunja)
}

// Entry is the TranscriptEntry of a recorded one.
func Entry(e store.TranscriptRecord) TranscriptEntry {
	return TranscriptEntry{ID: ID(e.ID), At: e.At, Source: string(e.Source), Kind: string(e.Kind),
		Author: e.Author, Detail: e.Detail, Ref: e.Ref, Body: e.Body, Key: optional(e.Key), Reviewer: optional(e.Reviewer)}
}

// storedPlan is the plan mode as Gordon stores it: the mode was named
// discuss, and its rows, labels, runs and commands still say so.
const storedPlan = "discuss"

// modeEnum is a stored mode's enum: discuss is PLAN, aws-apply AWS_APPLY.
func modeEnum(stored string) TaskMode {
	if stored == storedPlan {
		return TaskModePlan
	}
	return TaskMode(enumName(stored))
}

// enumName is a stored value's enum name: waiting_on_you is
// WAITING_ON_YOU, aws-apply AWS_APPLY.
func enumName(stored string) string {
	return strings.ToUpper(strings.ReplaceAll(stored, "-", "_"))
}

// storeStatus is a status enum's stored value.
func storeStatus(s TaskStatus) store.TaskStatus {
	return store.TaskStatus(strings.ToLower(string(s)))
}

// optional is nil for "", a pointer to s otherwise.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// uploadID is nil for store.NoUploadID, the upload's id otherwise.
func uploadID(id int64) *ID {
	if id == store.NoUploadID {
		return nil
	}
	u := ID(id)
	return &u
}

// AttachmentURL is where the web API serves attachment id's content
// (webapi.PathAttachment).
func AttachmentURL(id int64) string { return fmt.Sprintf("/api/attachments/%d", id) }

// AttachmentOf is the Attachment of a stored one: its url when its
// content is stored, else why not.
func AttachmentOf(a store.StoredAttachment) Attachment {
	out := Attachment{ID: ID(a.ID), VikunjaID: vikunjaID(a.VikunjaID), UploadID: uploadID(a.UploadID), FileName: a.FileName, ContentType: a.ContentType,
		Size: a.Size, CreatedAt: a.CreatedAt, Author: a.Author, Missing: optional(a.Missing)}
	if a.Missing == "" {
		u := AttachmentURL(a.ID)
		out.URL = &u
	}
	return out
}
