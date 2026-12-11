package apiv2

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// Task routes, ServeMux patterns: {id} is the Gordon task id. GET
// PathTask is the status read; POST PathTaskCommands sends a command.
const (
	PathTask         = Prefix + "tasks/{id}"
	PathTaskCommands = Prefix + "tasks/{id}/commands"
)

// IdempotencyKeyHeader carries a command's idempotency key: the same key
// on the same task is one command, however often it is sent.
const IdempotencyKeyHeader = "Idempotency-Key"

const (
	// taskTimeout bounds one task request's database round trips.
	taskTimeout = 5 * time.Second
	// maxTaskRequests bounds the status reads and commands in flight.
	maxTaskRequests = 4
	// maxCommandBody caps a command body: room for an ask's longest text
	// with every byte JSON-escaped (\u0001 is 6 bytes).
	maxCommandBody = 8 * event.MaxAskText
)

// Task route refusals, the error of their body.
const (
	ErrTasksNotConfigured = "task API not configured"
	ErrNoIdempotencyKey   = "the " + IdempotencyKeyHeader + " header is required"
	// ErrAgentCommand refuses a command only an agent sends, through
	// Gordon's MCP server: its reply would be posted as the agent's.
	ErrAgentCommand = "that command is an agent's or Gordon's own: agents send theirs through Gordon's MCP server"
	// ErrAgentKey refuses an idempotency key starting with
	// event.AgentKeyPrefix, which agents' commands use.
	ErrAgentKey = "idempotency keys starting with " + event.AgentKeyPrefix + " are reserved for agents' commands"
	// ErrSyntheticKey refuses an idempotency key starting with
	// event.SyntheticKeyPrefix, which Gordon's own start commands use.
	ErrSyntheticKey = "idempotency keys starting with " + event.SyntheticKeyPrefix + " are reserved for Gordon's own commands"
	// ErrNoVikunjaTask refuses a command on a task without a Vikunja
	// task: the router still reads every task it decides from Vikunja.
	ErrNoVikunjaTask = "the task has no Vikunja task: commands on it are not supported yet"
	// ErrWebKey refuses an idempotency key starting with
	// event.WebKeyPrefix, which the web app's commands use: one sent here
	// would share their delivery keys.
	ErrWebKey = "idempotency keys starting with " + event.WebKeyPrefix + " are reserved for the web app's commands"
)

// TaskStore is what the task routes read and write: the task rows and
// the inbox a command is stored in.
type TaskStore interface {
	TaskByID(ctx context.Context, id int64) (store.TaskRow, error)
	Accept(ctx context.Context, d store.Delivery) (int64, bool, error)
}

// TasksConfig enables the task routes: the store they read and write.
type TasksConfig struct {
	Store TaskStore
}

// WithTasks enables the task status and command routes; without it they
// answer 503.
func (a *API) WithTasks(c TasksConfig) *API {
	a.tasks = &c
	return a
}

// commandBody is a command request's body; the task comes from the path
// and the key from IdempotencyKeyHeader.
type commandBody struct {
	Command  event.CommandName      `json:"command"`
	Agent    string                 `json:"agent"`
	Relation *event.CommandRelation `json:"relation"`
	Comment  int64                  `json:"comment"`
	Message  int64                  `json:"message"`
	Text     string                 `json:"text"`
	// Proposals are the proposal ids an approve-subtasks or a
	// reject-subtasks decides: at least one (a command naming none is
	// refused; only the owner's one-word comment decides them all).
	Proposals []int64 `json:"proposals"`
	// FixSuggestions is a set-fix-suggestions' value.
	FixSuggestions *bool `json:"fix_suggestions"`
	// Project is the configured project a move moves the task to.
	Project string `json:"project"`
	// Resources are a set-resources' cores and memory choices.
	Resources *event.CommandResources `json:"resources"`
}

// CommandAccepted is the body of an accepted command: the worker decides
// it from the fresh task, its outcome lands in the decisions and, through
// the writes it causes, the task's transcript. Duplicate is a key already
// sent for the task: the first command sent with it is the one decided,
// so a duplicate leaves Command out (its body is not checked against the
// stored command).
type CommandAccepted struct {
	TaskID        int64             `json:"task_id"`
	VikunjaTaskID int64             `json:"vikunja_task_id"`
	Command       event.CommandName `json:"command,omitempty"`
	DeliveryKey   string            `json:"delivery_key"`
	Duplicate     bool              `json:"duplicate"`
}

// TaskStatus is the body of a status read: the task's typed row.
type TaskStatus struct {
	TaskID        int64  `json:"task_id"`
	VikunjaTaskID int64  `json:"vikunja_task_id,omitempty"`
	Project       string `json:"project"`
	Title         string `json:"title"`
	Status        string `json:"status"`
	Mode          string `json:"mode"`
	Agent         string `json:"agent"`
	Effort        string `json:"effort"`
	Local         bool   `json:"local"`
	ManualSteps   bool   `json:"manual_steps"`
	// FixSuggestions is the task's fix-suggestions flag, which
	// set-fix-suggestions sets.
	FixSuggestions bool `json:"fix_suggestions"`
}

// taskRequest runs the checks every task route shares: the method, the
// configuration, the task id and a slot (the owner check ran before it). It returns the id
// and the slot's release, or false once it answered.
func (a *API) taskRequest(w http.ResponseWriter, r *http.Request, methods ...string) (int64, func(), bool) {
	if !slices.Contains(methods, r.Method) {
		w.Header().Set("Allow", strings.Join(methods, ", "))
		writeJSON(w, http.StatusMethodNotAllowed, Error{Error: ErrMethodNotAllowed})
		return 0, nil, false
	}
	if a.tasks == nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ErrTasksNotConfigured})
		return 0, nil, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, Error{Error: ErrBadTaskID})
		return 0, nil, false
	}
	select {
	case a.taskSlots <- struct{}{}:
		return id, func() { <-a.taskSlots }, true
	default:
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonBusy})
		return 0, nil, false
	}
}

// taskStatus serves GET PathTask: the task's row.
func (a *API) taskStatus(w http.ResponseWriter, r *http.Request) {
	id, release, ok := a.taskRequest(w, r, http.MethodGet, http.MethodHead)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(r.Context(), taskTimeout)
	defer cancel()
	row, err := a.tasks.Store.TaskByID(ctx, id)
	if writeTaskError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, TaskStatus{TaskID: id, VikunjaTaskID: row.VikunjaID, Project: row.Project,
		Title: row.Title, Status: string(row.Status), Mode: string(row.Mode), Agent: row.Agent, Effort: row.Effort,
		Local: row.Local, ManualSteps: row.ManualSteps, FixSuggestions: row.FixSuggestions})
}

// taskCommand serves POST PathTaskCommands: the command is checked,
// stored in the inbox under its idempotency key and answered 202; the
// worker decides it.
func (a *API) taskCommand(w http.ResponseWriter, r *http.Request) {
	id, release, ok := a.taskRequest(w, r, http.MethodPost)
	if !ok {
		return
	}
	defer release()
	key := r.Header.Get(IdempotencyKeyHeader)
	if key == "" {
		writeJSON(w, http.StatusBadRequest, Error{Error: ErrNoIdempotencyKey})
		return
	}
	var body commandBody
	if status, err := decodeBody(w, r, maxCommandBody, &body); err != nil {
		writeJSON(w, status, Error{Error: err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), taskTimeout)
	defer cancel()
	row, err := a.tasks.Store.TaskByID(ctx, id)
	if writeTaskError(w, err) {
		return
	}
	if row.VikunjaID == store.NoVikunjaID {
		writeJSON(w, http.StatusConflict, Error{Error: ErrNoVikunjaTask})
		return
	}
	c := event.Command{Key: key, Task: row.VikunjaID, Name: body.Command, Agent: body.Agent, Relation: body.Relation,
		Comment: body.Comment, Message: body.Message, Text: body.Text, Proposals: body.Proposals,
		FixSuggestions: body.FixSuggestions, Project: body.Project, Resources: body.Resources}
	if slices.Contains(event.AgentCommands, c.Name) || slices.Contains(event.GordonCommands, c.Name) {
		writeJSON(w, http.StatusBadRequest, Error{Error: ErrAgentCommand})
		return
	}
	if strings.HasPrefix(key, event.AgentKeyPrefix) {
		writeJSON(w, http.StatusBadRequest, Error{Error: ErrAgentKey})
		return
	}
	if strings.HasPrefix(key, event.SyntheticKeyPrefix) {
		writeJSON(w, http.StatusBadRequest, Error{Error: ErrSyntheticKey})
		return
	}
	if strings.HasPrefix(key, event.WebKeyPrefix) {
		writeJSON(w, http.StatusBadRequest, Error{Error: ErrWebKey})
		return
	}
	if err := c.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, Error{Error: strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": ")})
		return
	}
	a.acceptCommand(ctx, w, id, c)
}

// acceptCommand stores c and answers 202, or 503 when the database failed.
func (a *API) acceptCommand(ctx context.Context, w http.ResponseWriter, id int64, c event.Command) {
	raw, err := json.Marshal(c)
	if err != nil {
		panic(err) // a plain struct always marshals
	}
	d := store.Delivery{Source: event.SourceCommand, DeliveryKey: c.DeliveryKey(), RequestKey: c.DeliveryKey(),
		Kind: event.CommandTask, Headers: map[string]string{}, Body: raw}
	_, dup, err := a.tasks.Store.Accept(ctx, d)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonDatabase})
		return
	}
	answer := CommandAccepted{TaskID: id, VikunjaTaskID: c.Task, Command: c.Name, DeliveryKey: d.DeliveryKey, Duplicate: dup}
	if dup {
		answer.Command = ""
	}
	writeJSON(w, http.StatusAccepted, answer)
}

// writeTaskError answers a failed task row read: 404 for no such task,
// 503 when the database failed. It reports whether it answered.
func writeTaskError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, store.ErrNoTask):
		writeJSON(w, http.StatusNotFound, Error{Error: ErrNoTask})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonDatabase})
	default:
		return false
	}
	return true
}
