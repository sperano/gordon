package mcp

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/transcript"
)

// ToolGetRequestStatus reads what became of a queued write.
const ToolGetRequestStatus = "get_request_status"

// RequestStatusReader reads how far a stored command got
// (store.Store.CommandProgress).
type RequestStatusReader interface {
	CommandProgress(ctx context.Context, deliveryKeys []string) (store.CommandProgress, bool, error)
}

// A queued write's states, get_request_status' status.
const (
	// RequestQueued: Gordon has not decided the write yet.
	RequestQueued = "queued"
	// RequestApplying: Gordon decided to make the write and has not
	// finished making it.
	RequestApplying = "applying"
	// RequestDone: the write is made.
	RequestDone = "done"
	// RequestRefused: Gordon decided not to make it (reason says why).
	RequestRefused = "refused"
	// RequestUnchanged: the task was already as the write asked.
	RequestUnchanged = "unchanged"
	// RequestFailed: Gordon gave up making it (reason says why).
	RequestFailed = "failed"
)

// requestFailedReason is a failure's reason when its row says none.
const requestFailedReason = "dead-lettered"

// toolNamePattern is what a tool argument may hold: a tool name's
// characters, so it never adds a key separator.
var toolNamePattern = regexp.MustCompile(`^[a-z_]+$`)

// maxToolNameLength bounds get_request_status' tool argument.
const maxToolNameLength = 64

var requestStatusTool = readTool(ToolGetRequestStatus, "Get request status", "What became of a write "+
	"you queued (its answer's task_id and request_id), any but a run's create_task: queued (not decided yet), applying (decided, not "+
	"made yet), done, refused or unchanged (reason says why), or failed (reason says why). A write is "+
	"made from the task's fresh state, so a read right after the call may still show the task as it was.",
	map[string]any{
		"tool": map[string]any{"type": "string", "maxLength": maxToolNameLength, "pattern": toolNamePattern.String(),
			"description": "The write tool called, e.g. move_task."},
		"request_id": map[string]any{"type": "string", "maxLength": MaxRequestIDLength,
			"pattern": event.CommandKeyPattern, "description": "The request_id of the write's answer."},
	}, "tool", "request_id")

type requestStatusArgs struct {
	taskArgs
	Tool      string `json:"tool"`
	RequestID string `json:"request_id"`
	// ask is whether an ask token calls, whose create_task is read.
	ask bool
}

// requestStatusCreateTask refuses a run's create_task, whose requests
// are keyed by their project (event.Command.DeliveryKey), not by a task;
// an ask's is a proposal of the asked task, read as its other writes.
const requestStatusCreateTask = "get_request_status does not read create_task requests: the task appears " +
	"in list_relations or search_tasks once created"

func (a requestStatusArgs) check() *toolError {
	if a.Tool == ToolCreateTask && !a.ask {
		return invalid(requestStatusCreateTask)
	}
	if len(a.Tool) > maxToolNameLength || !toolNamePattern.MatchString(a.Tool) {
		return invalid("tool must be 1 to %d characters of a-z _", maxToolNameLength)
	}
	if !validRequestID(a.RequestID) {
		return invalid("request_id must be 1 to %d characters of A-Z a-z 0-9 . _ : ~ -", MaxRequestIDLength)
	}
	return a.taskArgs.check()
}

// RequestStatus is get_request_status' answer.
type RequestStatus struct {
	TaskID    int64  `json:"task_id"`
	Tool      string `json:"tool"`
	RequestID string `json:"request_id"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
}

// getRequestStatus reads the write tool's request on the task task_id
// names (in the token's read scope): an agent's write (event.AgentKeyPrefix)
// or an ask's for the owner (event.AskKeyPrefix).
func (s *Server) getRequestStatus(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	a := requestStatusArgs{ask: readsAnyTask(ctx)}
	t, terr := s.resolve(ctx, own, raw, &a)
	if terr != nil {
		return nil, terr
	}
	if s.reads.Requests == nil {
		return nil, fail(ResultUnavailable, "request status unavailable here")
	}
	keys := []string{
		event.Command{Key: event.AgentKeyPrefix + a.Tool + "-" + a.RequestID, Task: t.Row.ID}.DeliveryKey(),
		event.Command{Key: event.AskKeyPrefix + a.Tool + "-" + a.RequestID, Task: t.Row.ID}.DeliveryKey(),
	}
	p, ok, err := s.reads.Requests.CommandProgress(ctx, keys)
	if err != nil {
		return nil, s.unavailable("request status", err)
	}
	if !ok {
		return nil, fail(ResultNotFound, "no %s request %q on task %d", a.Tool, a.RequestID, t.ID)
	}
	status, reason := requestState(p)
	return structured(RequestStatus{TaskID: t.ID, Tool: a.Tool, RequestID: a.RequestID, Status: status,
		Reason: reason}), nil
}

// requestState is the status of a stored command and its reason.
func requestState(p store.CommandProgress) (status, reason string) {
	switch p.State {
	case store.InboxPending:
		return RequestQueued, ""
	case store.InboxFailed:
		return RequestFailed, orFailed(p.Note)
	}
	switch verdict, why, _ := strings.Cut(p.Note, " "); verdict {
	case transcript.VerdictRefused:
		return RequestRefused, why
	case transcript.VerdictUnchanged:
		return RequestUnchanged, why
	}
	switch {
	case p.FailedActions > 0:
		return RequestFailed, orFailed(p.Failure)
	case p.OpenActions > 0:
		return RequestApplying, ""
	}
	return RequestDone, ""
}

func orFailed(reason string) string {
	if strings.TrimSpace(reason) == "" {
		return requestFailedReason
	}
	return reason
}
