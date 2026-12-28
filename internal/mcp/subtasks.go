package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// Subtask tool names: create_subtask is kept as create_subtasks with
// one do subtask.
const (
	ToolCreateSubtasks = "create_subtasks"
	ToolWaitSubtasks   = "wait_for_subtasks"
)

// AgentSubtaskReader reads an agent's subtasks (store.Store), to refuse early what
// the worker would refuse (a nested task, a batch past the per-task cap;
// the worker checks both again when it records the batch), and the
// task's latest run, which scopes a derived request id.
type AgentSubtaskReader interface {
	AgentSubtasksOf(ctx context.Context, task int64) (route.AgentSubtasks, error)
	LatestTaskRun(ctx context.Context, task int64) (string, error)
}

// derivedKeyHexLength is how much of the arguments' SHA-256 a derived
// request id keeps: 128 bits.
const derivedKeyHexLength = 32

// derivedKeyPrefix marks a request id Gordon derived from the arguments.
const derivedKeyPrefix = "sha-"

// subtasksNote tells the agent what create_subtasks queued.
const subtasksNote = "Queued: Gordon creates the subtasks under your task shortly. Each is a proposal " +
	"that waits for the owner's go (they may reject it), and appears in list_subtasks once created."

// waitNote tells the agent what wait_for_subtasks queued.
const waitNote = "Queued: end your run now. Gordon starts your task's next run once every subtask you wait " +
	"for is settled (done, won't do, rejected, cancelled, waiting on the owner, not created, or blocked for good), with " +
	"what happened to each."

// subtaskModes are the modes create_subtasks and create_task take: do,
// the one mode an agent's task may have, so the field is optional.
var subtaskModes = event.SubtaskModes

// commandSubtasks are the subtasks as the command takes them, an
// omitted mode read as do.
func commandSubtasks(items []event.CommandNewSubtask) []event.CommandNewSubtask {
	out := slices.Clone(items)
	for i := range out {
		if out[i].Mode == "" {
			out[i].Mode = event.SubtaskDo
		}
	}
	return out
}

var subtaskItemSchema = map[string]any{"type": "object", "additionalProperties": false,
	"required": []string{"title"}, "properties": map[string]any{
		"title": map[string]any{"type": "string", "maxLength": event.MaxSubtaskTitle},
		"description": map[string]any{"type": "string", "maxLength": event.MaxSubtaskDescText,
			"description": "Markdown (GitHub flavour); raw HTML is dropped."},
		"mode": map[string]any{"type": "string", "enum": subtaskModes,
			"description": "do, the only mode (the default): implements on its own branch once the owner " +
				"approves the proposal. For read-only research, ask instead."},
		"agent":    map[string]any{"type": "string", "description": "Agent variant; omitted: the project's default."},
		"effort":   map[string]any{"type": "string", "description": "Effort; omitted: the project's and agent's."},
		"priority": priorityProperty,
		"cores":    choiceProperty("cores"),
		"memory":   choiceProperty("memory"),
		"blocked_by": map[string]any{"type": "array", "uniqueItems": true, "description": "Positions (from 0) " +
			"of earlier subtasks of this call it waits for.", "items": map[string]any{"type": "integer", "minimum": 0}},
		"copy_attachments": copyAttachmentsProperty,
	}}

// subtaskTools are the agent subtask tools, after the other write tools.
var subtaskTools = []tool{
	writeTool(ToolCreateSubtasks, "Create subtasks", "Create subtasks of your task in its project (never "+
		"elsewhere; a subtask creates none of its own). With wake_when_done, end your run after the call: "+
		"Gordon starts your task's next run once they are all settled. Without request_id, an identical "+
		"call is done once.", map[string]any{
		"subtasks": map[string]any{"type": "array", "minItems": 1, "maxItems": event.MaxSubtasksPerCommand,
			"items": subtaskItemSchema},
		"wake_when_done": map[string]any{"type": "boolean"},
	}, "subtasks"),
	writeTool(ToolWaitSubtasks, "Wait for subtasks", "Ask Gordon to start your task's next run once these "+
		"subtasks (all your subtasks not yet reported to you, when omitted) are settled, then end your "+
		"run. Without request_id, an identical call is done once.", map[string]any{
		"task_ids": map[string]any{"type": "array", "uniqueItems": true, "maxItems": event.MaxWaitSubtasks,
			"description": "Gordon ids of subtasks you created.",
			"items":       map[string]any{"type": "integer", "minimum": 1}},
	}),
}

type subtasksArgs struct {
	writeArgs
	Subtasks []event.CommandNewSubtask `json:"subtasks"`
	Wake     bool                      `json:"wake_when_done"`
}

func (a subtasksArgs) check() *toolError {
	if n := len(a.Subtasks); n == 0 || n > event.MaxSubtasksPerCommand {
		return invalid("subtasks takes 1 to %d subtasks", event.MaxSubtasksPerCommand)
	}
	for i, item := range a.Subtasks {
		if err := checkPriority(item.Priority); err != nil {
			return invalid("subtask %d: %s", i, err.msg)
		}
	}
	return a.writeArgs.check()
}

// createSubtasks queues the subtasks of the token's own task.
func (s *Server) createSubtasks(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a subtasksArgs
	t, err := s.own(ctx, task, raw, &a)
	if err != nil {
		return nil, err
	}
	if err := s.checkCopies(ctx, t.ID, subtaskCopies(a.Subtasks)); err != nil {
		return nil, err
	}
	c := event.Command{Name: event.CommandCreateSubtasks,
		Subtasks: &event.CommandSubtasks{Items: commandSubtasks(a.Subtasks), Wake: a.Wake}}
	return s.sendSubtasks(ctx, ToolCreateSubtasks, t, a.writeArgs, c, len(a.Subtasks))
}

// createSubtask is create_subtask: create_subtasks with one do subtask.
func (s *Server) createSubtask(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a subtaskArgs
	t, err := s.own(ctx, task, raw, &a)
	if err != nil {
		return nil, err
	}
	c := event.Command{Name: event.CommandCreateSubtasks, Subtasks: &event.CommandSubtasks{
		Items: []event.CommandNewSubtask{{Title: a.Title, Description: a.Description, Mode: event.SubtaskDo,
			Priority: a.Priority}}}}
	return s.sendSubtasks(ctx, ToolCreateSubtask, t, a.writeArgs, c, 1)
}

// sendSubtasks refuses a create on a nested task or past the per-task
// cap, then sends c under the call's request id, or one derived from c.
func (s *Server) sendSubtasks(ctx context.Context, tool string, t scoped, w writeArgs, c event.Command,
	n int) (any, *toolError) {
	if err := s.checkSubtaskRoom(ctx, t, n); err != nil {
		return nil, err
	}
	if err := s.deriveRequestID(ctx, t, &w, c); err != nil {
		return nil, err
	}
	return s.sendWith(ctx, tool, t, w, c, subtasksNote)
}

// deriveRequestID gives a call without a request id one derived from
// what it asks and the logical run that makes it: the task's current run
// (LatestTaskRun) without a limit restart's -retry<n> suffix. A retry
// within the run, or the same call after a limit restart (which resumes
// the same work as <name>-retry<n>), is stored once; the same call in a
// later run (a wake, a follow-up) is new. Without a Subtasks reader every
// call stays a new request.
//
// The token names the task only (gmcp1_<task>_<mac>, the same for every
// run so a rebuilt Task renders the same spec), not the caller's run:
// the run is the task's newest active one, which is the caller's while
// the task has one agent run at a time.
func (s *Server) deriveRequestID(ctx context.Context, t scoped, w *writeArgs, c event.Command) *toolError {
	if w.RequestID != "" || s.reads.Subtasks == nil {
		return nil
	}
	latest, err := s.reads.Subtasks.LatestTaskRun(ctx, t.Row.ID)
	if err != nil {
		return s.unavailable("task runs", err)
	}
	w.RequestID = derivedRequestID(run.StripRetry(latest), c)
	return nil
}

// checkSubtaskRoom refuses n new subtasks of t when t is itself an
// agent's subtask (depth one) or they would pass the per-task cap.
func (s *Server) checkSubtaskRoom(ctx context.Context, t scoped, n int) *toolError {
	return s.checkRoom(ctx, t, n, true)
}

// checkProposalRoom refuses n new standalone proposals of t (an ask's
// create_task) past the per-task cap, which they share with t's
// subtasks; t may itself be an agent's subtask.
func (s *Server) checkProposalRoom(ctx context.Context, t scoped, n int) *toolError {
	return s.checkRoom(ctx, t, n, false)
}

// checkRoom refuses n new proposals of t past the per-task cap, and,
// for subtasks, on a t that is itself an agent's subtask.
func (s *Server) checkRoom(ctx context.Context, t scoped, n int, subtasks bool) *toolError {
	if s.reads.Subtasks == nil {
		return nil
	}
	have, err := s.reads.Subtasks.AgentSubtasksOf(ctx, t.Row.ID)
	if err != nil {
		return s.unavailable("agent subtasks", err)
	}
	if subtasks && have.Nested {
		return fail(ResultRefused, "your task is itself an agent's subtask: it creates no subtasks")
	}
	if had := len(have.Proposals()); had+n > route.MaxAgentSubtasksPerTask {
		return fail(ResultRefused, "your task has %d agent proposals of at most %d", had,
			route.MaxAgentSubtasksPerTask)
	}
	return nil
}

type waitArgs struct {
	writeArgs
	TaskIDs []int64 `json:"task_ids"`
}

func (a waitArgs) check() *toolError {
	if len(a.TaskIDs) > event.MaxWaitSubtasks {
		return invalid("task_ids takes at most %d tasks", event.MaxWaitSubtasks)
	}
	return a.writeArgs.check()
}

// waitForSubtasks queues the wake request of the token's own task over
// its subtasks task_ids (Gordon ids, as the command takes them).
func (s *Server) waitForSubtasks(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a waitArgs
	t, err := s.own(ctx, task, raw, &a)
	if err != nil {
		return nil, err
	}
	c := event.Command{Name: event.CommandWaitSubtasks}
	for _, id := range a.TaskIDs {
		row, err := s.reads.Store.TaskByID(ctx, id)
		switch {
		case errors.Is(err, store.ErrNoTask):
			return nil, fail(ResultRefused, "task %d is not a subtask you created", id)
		case err != nil:
			return nil, s.unavailable("task row", err)
		}
		c.WaitFor = append(c.WaitFor, row.ID)
	}
	if err := s.deriveRequestID(ctx, t, &a.writeArgs, c); err != nil {
		return nil, err
	}
	return s.sendWith(ctx, ToolWaitSubtasks, t, a.writeArgs, c, waitNote)
}

// derivedRequestID is the request id of a call without one in the
// logical run named runName: a digest of that name and what the call
// asks (c before its key and task are set).
func derivedRequestID(runName string, c event.Command) string {
	raw, err := json.Marshal(c)
	if err != nil {
		panic(err) // a command always marshals
	}
	h := sha256.New()
	h.Write([]byte(runName))
	h.Write([]byte{0})
	h.Write(raw)
	return derivedKeyPrefix + hex.EncodeToString(h.Sum(nil))[:derivedKeyHexLength]
}
