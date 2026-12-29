package mcp

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

// taskArgs is the task_id every tool takes; 0 is the agent's own task.
type taskArgs struct {
	TaskID int64 `json:"task_id"`
}

func (a taskArgs) taskID() int64 { return a.TaskID }

// check refuses a negative task id (0 is "omitted").
func (a taskArgs) check() *toolError {
	if a.TaskID < 0 {
		return &toolError{result: ResultInvalid, msg: "task_id must be a positive integer", rpc: true}
	}
	return nil
}

// Task is get_task's answer.
type Task struct {
	TaskSummary
	Effort      string `json:"effort"`
	Local       bool   `json:"local"`
	ManualSteps bool   `json:"manual_steps"`
	// FixSuggestions is the fix-suggestions flag: review bots'
	// suggestions, not only their blocking findings, start follow-ups on
	// the task's pull requests.
	FixSuggestions bool `json:"fix_suggestions"`
	// Own is true for the token's task.
	Own bool `json:"own"`
	// Description is the task's description, in DescriptionFormat: ""
	// while the task has none.
	Description string `json:"description"`
	// DescriptionFormat is "html" (imported) or "markdown" (edited in
	// Gordon).
	DescriptionFormat string `json:"description_format"`
}

// TaskSummary is a task as relation and subtask lists show it.
type TaskSummary struct {
	ID      int64  `json:"id"`
	Project string `json:"project"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Mode    string `json:"mode"`
	Agent   string `json:"agent"`
	// Priority is one of event.TaskPriorities, or event.PriorityNone.
	Priority string `json:"priority"`
}

func summary(id int64, r store.TaskRow) TaskSummary {
	return TaskSummary{ID: id, Project: r.Project, Title: r.Title,
		Status: string(r.Status), Mode: string(r.Mode), Agent: r.Agent, Priority: priorityName(r.Priority)}
}

// scopedArgs are a tool's arguments: they embed taskArgs and check
// their own values.
type scopedArgs interface {
	taskID() int64
	check() *toolError
}

// resolve decodes a call's arguments into args (a pointer), checks them
// and resolves their task.
func (s *Server) resolve(ctx context.Context, own int64, raw json.RawMessage, args scopedArgs) (scoped, *toolError) {
	if err := decodeArgs(raw, args); err != nil {
		return scoped{}, err
	}
	if err := args.check(); err != nil {
		return scoped{}, err
	}
	return s.target(ctx, own, args.taskID())
}

func (s *Server) getTask(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	return s.readTask(ctx, own, raw, true)
}

func (s *Server) readTask(ctx context.Context, own int64, raw json.RawMessage, markOwn bool) (any, *toolError) {
	var a taskArgs
	t, err := s.resolve(ctx, own, raw, &a)
	if err != nil {
		return nil, err
	}
	d, derr := s.reads.Store.TaskDescription(ctx, t.ID)
	if derr != nil {
		return nil, s.unavailable("task description", derr)
	}
	p, err := s.priorities(ctx, []int64{t.ID})
	if err != nil {
		return nil, err
	}
	t.Row.Priority = p[t.ID]
	// own is the caller's Gordon id: target found its row by it.
	return structured(Task{TaskSummary: summary(t.ID, t.Row), Effort: t.Row.Effort, Local: t.Row.Local,
		ManualSteps: t.Row.ManualSteps, FixSuggestions: t.Row.FixSuggestions, Own: markOwn && t.Row.ID == own,
		Description: d.Text, DescriptionFormat: string(d.Format)}), nil
}

type transcriptArgs struct {
	taskArgs
	After int64 `json:"after"`
	Limit int   `json:"limit"`
}

func (a transcriptArgs) check() *toolError {
	if err := a.taskArgs.check(); err != nil {
		return err
	}
	if a.After < 0 {
		return &toolError{result: ResultInvalid, msg: "after must not be negative", rpc: true}
	}
	if a.Limit < 0 || a.Limit > MaxTranscriptLimit {
		return &toolError{result: ResultInvalid, rpc: true,
			msg: "limit must be from 0 to " + strconv.Itoa(MaxTranscriptLimit)}
	}
	return nil
}

// Transcript is read_transcript's answer; Next, when set, is the after
// of the following page.
type Transcript struct {
	TaskID  int64             `json:"task_id"`
	Entries []TranscriptEntry `json:"entries"`
	Next    int64             `json:"next,omitempty"`
}

// TranscriptEntry is one transcript entry. Body is the imported HTML for
// source vikunja, Markdown for github, empty for gordon. An untrusted
// entry (transcript.Untrusted: a GitHub comment by anyone but the owner
// or an agent) has no body and BodyOmitted set; its Ref is the comment's
// URL.
type TranscriptEntry struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Source string    `json:"source"`
	Kind   string    `json:"kind"`
	Author string    `json:"author,omitempty"`
	Detail string    `json:"detail,omitempty"`
	Ref    string    `json:"ref,omitempty"`
	Body   string    `json:"body,omitempty"`
	// BodyOmitted marks an untrusted entry whose body is left out.
	BodyOmitted bool `json:"body_omitted,omitempty"`
}

func (s *Server) readTranscript(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	var a transcriptArgs
	t, err := s.resolve(ctx, own, raw, &a)
	if err != nil {
		return nil, err
	}
	limit := a.Limit
	if limit == 0 {
		limit = DefaultTranscriptLimit
	}
	records, rerr := s.reads.Store.TaskTranscript(ctx, t.ID, a.After, limit)
	if rerr != nil {
		return nil, s.unavailable("transcript", rerr)
	}
	out := Transcript{TaskID: t.ID, Entries: make([]TranscriptEntry, 0, len(records))}
	for _, e := range records {
		out.Entries = append(out.Entries, transcriptEntry(e))
	}
	if len(records) == limit {
		out.Next = records[len(records)-1].ID
	}
	return structured(out), nil
}

// notesRule is how an agent reads the owner's notes: the server
// instructions of every token that plans or answers, and read_transcript's
// description, say it.
const notesRule = "The owner's notes (read_transcript's owner_message entries with detail note) are the " +
	"owner's messages that started nothing: read them before planning or answering; where one contradicts " +
	"the task's description, the later of the two wins. A note whose author is an agent is an ask's, recorded " +
	"for the owner in its own words."

// transcriptEntry is e as read_transcript answers it: an untrusted
// entry's body is left out, as in a run's prompt.
func transcriptEntry(e store.TranscriptRecord) TranscriptEntry {
	out := TranscriptEntry{ID: e.ID, At: e.At, Source: string(e.Source), Kind: string(e.Kind),
		Author: e.Author, Detail: e.Detail, Ref: e.Ref, Body: e.Body}
	if transcript.Untrusted(e) {
		out.Body, out.BodyOmitted = "", true
	}
	return out
}

// Relations is list_relations' answer.
type Relations struct {
	TaskID    int64      `json:"task_id"`
	Relations []Relation `json:"relations"`
}

// Relation is one related task and how it stands to the read task.
type Relation struct {
	Kind string      `json:"kind"`
	Task TaskSummary `json:"task"`
}

// relatedOf reads the tasks related to the call's task that the token
// reads: a related task's relations two hops from the token's task are
// left out.
func (s *Server) relatedOf(ctx context.Context, own int64, raw json.RawMessage) (int64, []store.RelatedTask, *toolError) {
	var a taskArgs
	t, err := s.resolve(ctx, own, raw, &a)
	if err != nil {
		return 0, nil, err
	}
	related, rerr := s.reads.Store.TaskRelationsOf(ctx, t.ID)
	if rerr != nil {
		return 0, nil, s.unavailable("task relations", rerr)
	}
	visible := make([]store.RelatedTask, 0, len(related))
	ids := make([]int64, 0, len(related))
	for _, r := range related {
		if t.within(r.ID) {
			visible, ids = append(visible, r), append(ids, r.ID)
		}
	}
	p, err := s.priorities(ctx, ids)
	if err != nil {
		return 0, nil, err
	}
	for i := range visible {
		visible[i].Row.Priority = p[visible[i].ID]
	}
	return t.ID, visible, nil
}

func (s *Server) listRelations(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	id, related, err := s.relatedOf(ctx, own, raw)
	if err != nil {
		return nil, err
	}
	out := Relations{TaskID: id, Relations: make([]Relation, len(related))}
	for i, r := range related {
		out.Relations[i] = Relation{Kind: string(r.Kind), Task: summary(r.ID, r.Row)}
	}
	return structured(out), nil
}

// Subtasks is list_subtasks' answer.
type Subtasks struct {
	TaskID   int64         `json:"task_id"`
	Subtasks []TaskSummary `json:"subtasks"`
}

func (s *Server) listSubtasks(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	id, related, err := s.relatedOf(ctx, own, raw)
	if err != nil {
		return nil, err
	}
	out := Subtasks{TaskID: id, Subtasks: []TaskSummary{}}
	for _, r := range related {
		if r.Kind == store.RelatedSubtask {
			out.Subtasks = append(out.Subtasks, summary(r.ID, r.Row))
		}
	}
	return structured(out), nil
}
