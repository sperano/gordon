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
	mode := TaskMode(enumName(string(v.Row.Mode)))
	if !mode.IsValid() {
		return TaskSummary{}, fmt.Errorf("task %d: unknown mode %q", v.ID, v.Row.Mode)
	}
	return TaskSummary{ID: ID(v.ID), VikunjaID: int(v.Row.VikunjaID), Project: v.Row.Project, Title: v.Row.Title,
		Status: status, Mode: mode, Agent: optional(v.Row.Agent), Effort: optional(v.Row.Effort),
		Local: v.Row.Local, ManualSteps: v.Row.ManualSteps, FixSuggestions: v.Row.FixSuggestions,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}, nil
}

// Entry is the TranscriptEntry of a recorded one.
func Entry(e store.TranscriptRecord) TranscriptEntry {
	return TranscriptEntry{ID: ID(e.ID), At: e.At, Source: string(e.Source), Kind: string(e.Kind),
		Author: e.Author, Detail: e.Detail, Ref: e.Ref, Body: e.Body}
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
