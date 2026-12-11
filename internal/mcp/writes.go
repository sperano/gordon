package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// Commands stores an agent's commands in the inbox (store.Store): the
// worker decides them from fresh state and writes them through the
// outbox, like the /v2/ API's.
type Commands interface {
	AcceptAgentCommand(ctx context.Context, c event.Command) (string, bool, error)
}

// Write tool names.
const (
	ToolPostComment   = "post_comment"
	ToolCreateSubtask = "create_subtask"
	ToolSetRelation   = "set_relation"
	ToolSetFlag       = "set_flag"
)

// MaxRequestIDLength bounds a write tool's request_id.
const MaxRequestIDLength = 64

// requestIDPattern is what a request_id may hold, an idempotency key's
// characters.
var requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9._:~-]+$`)

// randomKeyBytes is the entropy of a request id Gordon picks.
const randomKeyBytes = 16

// RandomRequestID is a fresh request id, for a write call without one.
func RandomRequestID() string {
	b := make([]byte, randomKeyBytes)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return hex.EncodeToString(b)
}

var requestIDProperty = map[string]any{"type": "string", "maxLength": MaxRequestIDLength,
	"pattern": requestIDPattern.String(), "description": "Your id for this request: a call repeated with the " +
		"same request_id (after a lost answer) is done once. Omitted: every call is a new request."}

func writeTool(name, title, description string, props map[string]any, required ...string) tool {
	all := map[string]any{"request_id": requestIDProperty}
	for k, v := range props {
		all[k] = v
	}
	schema := map[string]any{"type": "object", "properties": all, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return tool{Name: name, Title: title, Description: description, InputSchema: schema,
		Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false,
			"openWorldHint": false}}
}

// acceptedNote tells the agent what an accepted write means.
const acceptedNote = "Queued: Gordon writes it to the task shortly, from the task's fresh state."

// writeTools are the write tools, after the steps tools.
var writeTools = []tool{
	writeTool(ToolPostComment, "Post comment", "Post a reply on your task's thread in Gordon, as yours (it is "+
		"not a Vikunja comment). Markdown (GitHub flavour); raw HTML is dropped. The owner and the transcript "+
		"read it as your reply.",
		map[string]any{"text": map[string]any{"type": "string", "maxLength": event.MaxCommentText,
			"description": "Markdown."}}, "text"),
	writeTool(ToolCreateSubtask, "Create subtask", "Propose one do subtask of your task in its project: "+
		"create_subtasks with one subtask, which waits for the owner's go. Prefer create_subtasks.", map[string]any{
		"title": map[string]any{"type": "string", "maxLength": event.MaxSubtaskTitle},
		"description": map[string]any{"type": "string", "maxLength": event.MaxSubtaskDescText,
			"description": "Markdown (GitHub flavour); raw HTML is dropped."},
	}, "title"),
	writeTool(ToolSetRelation, "Set relation", "Relate your task to another task, or remove that relation: "+
		"the other task must be in your task's project or already related to it.", map[string]any{
		"kind": map[string]any{"type": "string", "enum": event.RelationKinds,
			"description": "How your task stands to the other: its parent, subtask, blocked_by, blocking, related."},
		"other_task_id": map[string]any{"type": "integer", "minimum": 1, "description": "Gordon task id."},
		"remove":        map[string]any{"type": "boolean", "description": "Remove the relation instead."},
	}, "kind", "other_task_id"),
	writeTool(ToolSetFlag, "Set flag", "Set or clear a flag of your task: local (only an agent on the owner's "+
		"machine can finish it) or manual_steps (the owner runs steps by hand after the merge; declare "+
		"runnable steps with set_post_merge_steps instead).", map[string]any{
		"flag":  map[string]any{"type": "string", "enum": event.FlagNames},
		"value": map[string]any{"type": "boolean"},
	}, "flag", "value"),
}

// Accepted is a write tool's answer: Gordon queued the request and
// writes it shortly; Duplicate is a request_id queued before, whose
// first request is the one written.
type Accepted struct {
	TaskID    int64  `json:"task_id"`
	RequestID string `json:"request_id"`
	Duplicate bool   `json:"duplicate"`
	Note      string `json:"note"`
}

// writeArgs is the request_id every write tool takes.
type writeArgs struct {
	RequestID string `json:"request_id"`
}

func (a writeArgs) check() *toolError {
	if a.RequestID != "" && (len(a.RequestID) > MaxRequestIDLength || !requestIDPattern.MatchString(a.RequestID)) {
		return invalid("request_id must be 1 to %d characters of A-Z a-z 0-9 . _ : ~ -", MaxRequestIDLength)
	}
	return nil
}

func invalid(format string, args ...any) *toolError {
	e := fail(ResultInvalid, format, args...)
	e.rpc = true
	return e
}

// withCommands answers unavailable without an inbox to store commands in.
func (s *Server) withCommands(r runner) runner {
	return func(ctx context.Context, task int64, args json.RawMessage) (any, *toolError) {
		if s.reads.Commands == nil {
			return nil, fail(ResultUnavailable, "write tools unavailable here")
		}
		return r(ctx, task, args)
	}
}

// send stores command c of tool on task t (the token's own, or for a
// workstation call the task it named), keyed by
// event.AgentKeyPrefix (event.WorkstationKeyPrefix for a workstation
// call), the tool and the call's request id (a fresh one
// when it has none).
func (s *Server) send(ctx context.Context, tool string, t scoped, w writeArgs, c event.Command) (any, *toolError) {
	return s.sendWith(ctx, tool, t, w, c, acceptedNote)
}

// sendWith is send, its answer noting note.
func (s *Server) sendWith(ctx context.Context, tool string, t scoped, w writeArgs, c event.Command,
	note string) (any, *toolError) {
	id := w.RequestID
	if id == "" {
		id = s.newRequestID()
	}
	_, workstation := pinned(ctx)
	prefix := event.AgentKeyPrefix
	if workstation {
		// Counted against the workstation's limit across tasks.
		prefix = event.WorkstationKeyPrefix
	}
	c.Key, c.Task = prefix+tool+"-"+id, t.Row.VikunjaID
	if workstation && c.Name == event.CommandComment {
		// One token for every local agent: its reply names the identity.
		c.Agent = IdentityWorkstation
	}
	if err := c.Validate(); err != nil {
		return nil, invalid("%s", strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": "))
	}
	_, dup, err := s.reads.Commands.AcceptAgentCommand(ctx, c)
	if errors.Is(err, store.ErrAgentCommandLimit) {
		return nil, limitRefusal(workstation)
	}
	if err != nil {
		return nil, s.unavailable("inbox", err)
	}
	return structured(Accepted{TaskID: t.ID, RequestID: id, Duplicate: dup, Note: note}), nil
}

// limitRefusal answers a write past its limit: the task's, or for a
// workstation call either the task's or the workstation's across tasks.
func limitRefusal(workstation bool) *toolError {
	if workstation {
		return fail(ResultRefused, "the task reached its limit of %d writes per %s, or the workstation its limit "+
			"of %d writes per %s across tasks, retry later", store.MaxAgentCommandsPerTask, store.AgentCommandWindow,
			store.MaxWorkstationCommands, store.AgentCommandWindow)
	}
	return fail(ResultRefused, "your task reached its limit of %d writes per %s, retry later",
		store.MaxAgentCommandsPerTask, store.AgentCommandWindow)
}

// own decodes a write call's arguments into args (a pointer) and
// resolves the token's own task: write tools write nowhere else.
func (s *Server) own(ctx context.Context, task int64, raw json.RawMessage, args interface{ check() *toolError }) (scoped, *toolError) {
	if err := decodeArgs(raw, args); err != nil {
		return scoped{}, err
	}
	if err := args.check(); err != nil {
		return scoped{}, err
	}
	return s.target(ctx, task, 0)
}

type commentArgs struct {
	writeArgs
	Text string `json:"text"`
}

func (s *Server) postComment(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a commentArgs
	t, err := s.own(ctx, task, raw, &a)
	if err != nil {
		return nil, err
	}
	return s.send(ctx, ToolPostComment, t, a.writeArgs, event.Command{Name: event.CommandComment, Text: a.Text})
}

type subtaskArgs struct {
	writeArgs
	Title       string `json:"title"`
	Description string `json:"description"`
}

type flagArgs struct {
	writeArgs
	Flag  event.FlagName `json:"flag"`
	Value *bool          `json:"value"`
}

func (a flagArgs) check() *toolError {
	if a.Value == nil {
		return invalid("value is required")
	}
	return a.writeArgs.check()
}

func (s *Server) setFlag(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a flagArgs
	t, err := s.own(ctx, task, raw, &a)
	if err != nil {
		return nil, err
	}
	return s.send(ctx, ToolSetFlag, t, a.writeArgs, event.Command{Name: event.CommandSetFlag,
		Flag: &event.CommandFlag{Name: a.Flag, Set: *a.Value}})
}

type relationArgs struct {
	writeArgs
	Kind   event.RelationKind `json:"kind"`
	Other  int64              `json:"other_task_id"`
	Remove bool               `json:"remove"`
}

func (a relationArgs) check() *toolError {
	if a.Other <= 0 {
		return invalid("other_task_id must be a positive Gordon task id")
	}
	return a.writeArgs.check()
}

// setRelation relates the token's task to a task of its project or one
// already related to it: an agent cannot reach, and then read, any other
// task through a relation it sets.
func (s *Server) setRelation(ctx context.Context, task int64, raw json.RawMessage) (any, *toolError) {
	var a relationArgs
	t, err := s.own(ctx, task, raw, &a)
	if err != nil {
		return nil, err
	}
	other, terr := s.relatable(ctx, t, a.Other)
	if terr != nil {
		return nil, terr
	}
	return s.send(ctx, ToolSetRelation, t, a.writeArgs, event.Command{Name: event.CommandSetRelation,
		Relation: &event.CommandRelation{Kind: a.Kind, Other: other.VikunjaID, Remove: a.Remove}})
}

// relatable is the row of Gordon task id when the token's task t may
// relate to it: in t's project, or already related to t. Any other task
// is refused the same whether or not it exists.
func (s *Server) relatable(ctx context.Context, t scoped, id int64) (store.TaskRow, *toolError) {
	refused := fail(ResultRefused, "task %d is neither in your task's project nor related to it", id)
	if id == t.ID {
		return store.TaskRow{}, invalid("a task cannot relate to itself")
	}
	row, err := s.reads.Store.TaskByID(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return store.TaskRow{}, refused
	case err != nil:
		return store.TaskRow{}, s.unavailable("task row", err)
	case row.Project == t.Row.Project:
		return vikunjaRelatable(row, id)
	}
	related, err := s.reads.Store.TaskRelationsOf(ctx, t.ID)
	if err != nil {
		return store.TaskRow{}, s.unavailable("task relations", err)
	}
	for _, r := range related {
		if r.ID == id {
			return vikunjaRelatable(row, id)
		}
	}
	return store.TaskRow{}, refused
}

// vikunjaRelatable is row, the task id a relation may reach, unless it
// has no Vikunja task: a set-relation names the other task by its
// Vikunja id.
func vikunjaRelatable(row store.TaskRow, id int64) (store.TaskRow, *toolError) {
	if row.VikunjaID == store.NoVikunjaID {
		return store.TaskRow{}, fail(ResultRefused, "task %d has no Vikunja task: relations to it are not supported yet", id)
	}
	return row, nil
}
