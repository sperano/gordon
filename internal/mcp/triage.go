package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// The cluster triage identity's tools.
const (
	ToolFileTriageTask  = "file_triage_task"
	ToolFindTriageTasks = "find_triage_tasks"
)

// MaxFingerprintLength bounds a fingerprint.
const MaxFingerprintLength = 512

// MaxTriageRelations bounds the earlier triage tasks a filed task is
// related to (a regression's).
const MaxTriageRelations = 8

// MaxTriageMatches bounds find_triage_tasks' answer: the newest matches.
const MaxTriageMatches = 20

// fingerprintPattern is a triage fingerprint,
// <namespace>/<owner kind>/<owner name>/<reason>: Kubernetes names and
// a reason, no space, backtick or HTML.
var fingerprintPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+){3}$`)

// fingerprintLinePrefix and fingerprintLineSuffix frame the fingerprint
// line withFingerprint appends.
const (
	fingerprintLinePrefix = "Fingerprint: `"
	fingerprintLineSuffix = "`"
)

// fingerprintLineReserve is the room the appended fingerprint line takes
// at most: its separating blank line, its frame and the longest
// fingerprint.
const fingerprintLineReserve = len("\n\n"+fingerprintLinePrefix+fingerprintLineSuffix) + MaxFingerprintLength

// MaxTriageDescription bounds file_triage_task's description, so the
// fingerprint line still fits in event.MaxSubtaskDescText.
const MaxTriageDescription = event.MaxSubtaskDescText - fingerprintLineReserve

// triageSearchFilter is the Vikunja filter of the fingerprint search:
// open and done tasks, so a regression is filed as a new related task.
const triageSearchFilter = "done = false || done = true"

// triageInstructions is what initialize tells the cluster triage agent.
const triageInstructions = "Gordon's cluster triage tools. find_triage_tasks lists the open and done tasks filed " +
	"for a fingerprint; file_triage_task files a task in a configured project, marked as the cluster triage's, " +
	"in its backlog (nothing starts it but the owner). Relate a regression to the done tasks of its " +
	"fingerprint. github_rate_limits reads the GitHub App's shared rate limits. Everything is private: never put a task id, title or description in a public place."

// filedNote tells the agent what file_triage_task queued.
const filedNote = "Queued: Gordon creates the task in the project's backlog shortly; find_triage_tasks lists it " +
	"once created. Repeat a call only with the same request_id."

var fingerprintProperty = map[string]any{"type": "string", "maxLength": MaxFingerprintLength,
	"pattern": fingerprintPattern.String(), "description": "<namespace>/<owner kind>/<owner name>/<reason>."}

// triageToolList is the answer of tools/list to the cluster triage.
var triageToolList = []tool{
	{Name: ToolFindTriageTasks, Title: "Find triage tasks", Description: "The open and done tasks the cluster " +
		"triage filed for a fingerprint (the newest " + strconv.Itoa(MaxTriageMatches) + "), with their status.",
		InputSchema: map[string]any{"type": "object", "additionalProperties": false,
			"required": []string{"fingerprint"}, "properties": map[string]any{"fingerprint": fingerprintProperty}},
		Annotations: map[string]any{"readOnlyHint": true, "openWorldHint": false}},
	writeTool(ToolFileTriageTask, "File triage task", "File a task in a configured project, marked as the "+
		"cluster triage's. Gordon appends the fingerprint to the description unless it holds it already.",
		map[string]any{
			"project":     map[string]any{"type": "string", "maxLength": event.MaxProjectNameLength, "description": "Gordon project name."},
			"title":       map[string]any{"type": "string", "maxLength": event.MaxSubtaskTitle},
			"description": map[string]any{"type": "string", "maxLength": MaxTriageDescription, "description": "Markdown (GitHub flavour); raw HTML is dropped."},
			"fingerprint": fingerprintProperty,
			"related_task_ids": map[string]any{"type": "array", "uniqueItems": true, "maxItems": MaxTriageRelations,
				"description": "Gordon ids of earlier triage tasks (from find_triage_tasks) this one is related to.",
				"items":       map[string]any{"type": "integer", "minimum": 1}},
		}, "project", "title", "fingerprint"),
	triageMoveTool,
	rateLimitsTool,
}

// triageRunners are the cluster triage identity's tools; with no inbox
// or project list they answer unavailable.
func (s *Server) triageRunners() map[string]runner {
	return map[string]runner{
		ToolFindTriageTasks:  s.withTriage(s.findTriageTasks),
		ToolFileTriageTask:   s.withTriage(s.fileTriageTask),
		ToolMoveTask:         s.withTriage(s.triageMoveTask),
		ToolGitHubRateLimits: s.githubRateLimits,
	}
}

func (s *Server) withTriage(r runner) runner {
	return func(ctx context.Context, task int64, args json.RawMessage) (any, *toolError) {
		if s.reads.Commands == nil || s.reads.Projects == nil {
			return nil, fail(ResultUnavailable, "triage tools unavailable here")
		}
		return r(ctx, task, args)
	}
}

func checkFingerprint(fp string) *toolError {
	if len(fp) > MaxFingerprintLength || !fingerprintPattern.MatchString(fp) {
		return invalid("fingerprint must be <namespace>/<owner kind>/<owner name>/<reason>, at most %d "+
			"characters of A-Z a-z 0-9 . _ -", MaxFingerprintLength)
	}
	return nil
}

// isTriageTask reports whether a Vikunja task is the cluster triage's
// task of fingerprint fp ("" for any).
func isTriageTask(t event.Task, fp string) bool {
	return slices.Contains(t.Labels, route.ClusterTriageLabel) && (fp == "" || holdsFingerprint(t.Description, fp))
}

// holdsFingerprint reports whether text holds fingerprint fp as a whole
// token: an occurrence with no fingerprint character (nor a slash) right
// before or after it, so a longer fingerprint holding fp does not count.
// A period ending a sentence after it does not continue it.
func holdsFingerprint(text, fp string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], fp)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(fp)
		if (start == 0 || !isFingerprintByte(text[start-1])) && endsToken(text, end) {
			return true
		}
		from = start + 1
	}
}

// endsToken reports whether a fingerprint ending at text[end] ends there:
// at the end of text, before a byte that cannot continue it, or before a
// period that is itself followed by one of those (a sentence's end).
func endsToken(text string, end int) bool {
	if end < len(text) && text[end] == '.' {
		end++
	}
	return end == len(text) || !isFingerprintByte(text[end])
}

// isFingerprintByte reports whether b can continue a fingerprint.
func isFingerprintByte(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || strings.IndexByte("._-/", b) >= 0
}

// TriageTask is a task find_triage_tasks found: TaskID is 0 while the
// task sync has not mirrored it yet (Status is then "").
type TriageTask struct {
	TaskID  int64  `json:"task_id"`
	Project string `json:"project,omitempty"`
	Title   string `json:"title"`
	Done    bool   `json:"done"`
	Status  string `json:"status,omitempty"`
}

// TriageMatches is find_triage_tasks' answer, oldest first.
type TriageMatches struct {
	Fingerprint string       `json:"fingerprint"`
	Tasks       []TriageTask `json:"tasks"`
}

type findArgs struct {
	Fingerprint string `json:"fingerprint"`
}

// findTriageTasks lists the cluster triage's tasks of a fingerprint, the
// tasks labelled cluster-triage whose description holds it: Vikunja's
// search for the ones it holds (filed before Gordon created its tasks
// itself), then Gordon's own, newer.
func (s *Server) findTriageTasks(ctx context.Context, _ int64, raw json.RawMessage) (any, *toolError) {
	var a findArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	if err := checkFingerprint(a.Fingerprint); err != nil {
		return nil, err
	}
	found, err := s.reads.Vikunja.SearchTasks(ctx, a.Fingerprint, triageSearchFilter)
	if err != nil {
		return nil, s.vikunjaError("task search", err)
	}
	found = slices.DeleteFunc(found, func(t event.Task) bool { return !isTriageTask(t, a.Fingerprint) })
	slices.SortFunc(found, func(x, y event.Task) int { return cmp.Compare(x.ID, y.ID) })
	out := TriageMatches{Fingerprint: a.Fingerprint, Tasks: []TriageTask{}}
	for _, t := range found {
		m := TriageTask{Title: t.Title, Done: t.Done}
		id, row, err := s.reads.Store.TaskByKey(ctx, t.ID)
		switch {
		case err == nil:
			m.TaskID, m.Project, m.Status = id, row.Project, string(row.Status)
		case !errors.Is(err, pgx.ErrNoRows):
			return nil, s.unavailable("task row", err)
		}
		out.Tasks = append(out.Tasks, m)
	}
	own, err := s.reads.Store.GordonTasksLabelled(ctx, route.ClusterTriageLabel, a.Fingerprint,
		func(d string) bool { return holdsFingerprint(d, a.Fingerprint) }, MaxTriageMatches)
	if err != nil {
		return nil, s.unavailable("triage tasks", err)
	}
	for _, t := range own {
		out.Tasks = append(out.Tasks, TriageTask{TaskID: t.ID, Project: t.Project, Title: t.Title,
			Done: t.Status == store.StatusDone || t.Status == store.StatusWontDo, Status: string(t.Status)})
	}
	out.Tasks = out.Tasks[max(0, len(out.Tasks)-MaxTriageMatches):]
	return structured(out), nil
}

// FiledTask is file_triage_task's answer: Gordon queued the task, or a
// request_id queued before (Duplicate), whose first request is the one
// created.
type FiledTask struct {
	Project   string `json:"project"`
	RequestID string `json:"request_id"`
	Duplicate bool   `json:"duplicate"`
	Note      string `json:"note"`
}

type fileArgs struct {
	writeArgs
	Project     string  `json:"project"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Fingerprint string  `json:"fingerprint"`
	Related     []int64 `json:"related_task_ids"`
}

func (a fileArgs) check() *toolError {
	if err := checkFingerprint(a.Fingerprint); err != nil {
		return err
	}
	if len(a.Description) > MaxTriageDescription {
		return invalid("description is over %d bytes (room is kept for the fingerprint line)", MaxTriageDescription)
	}
	if len(a.Related) > MaxTriageRelations {
		return invalid("related_task_ids takes at most %d tasks", MaxTriageRelations)
	}
	return a.writeArgs.check()
}

// fileTriageTask queues a create-task of origin cluster-triage in a
// configured project, related to earlier triage tasks.
func (s *Server) fileTriageTask(ctx context.Context, _ int64, raw json.RawMessage) (any, *toolError) {
	var a fileArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	if err := a.check(); err != nil {
		return nil, err
	}
	if !s.reads.Projects(a.Project) {
		return nil, fail(ResultNotFound, "project %q is not configured in Gordon", a.Project)
	}
	// A triage task is work to implement: do, whatever the project's
	// default mode (ask by default, which would only answer it).
	nt := event.CommandNewTask{Title: a.Title, Description: withFingerprint(a.Description, a.Fingerprint),
		Mode: event.NewTaskDo, Origin: event.OriginClusterTriage}
	for _, id := range a.Related {
		other, err := s.triageTaskKey(ctx, id)
		if err != nil {
			return nil, err
		}
		nt.Relations = append(nt.Relations, event.CommandRelation{Kind: event.RelationRelated, Other: other})
	}
	id := a.RequestID
	if id == "" {
		id = s.newRequestID()
	}
	c := event.Command{Key: event.AgentKeyPrefix + ToolFileTriageTask + "-" + id, Name: event.CommandCreateTask,
		Project: a.Project, NewTask: &nt}
	if err := c.Validate(); err != nil {
		return nil, invalid("%s", strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": "))
	}
	_, dup, err := s.reads.Commands.AcceptAgentCommand(ctx, c)
	if errors.Is(err, store.ErrAgentCommandLimit) {
		return nil, fail(ResultRefused, "the cluster triage reached its limit of %d filed tasks per %s, retry later",
			store.MaxAgentProjectCommands, store.AgentCommandWindow)
	}
	if err != nil {
		return nil, s.unavailable("inbox", err)
	}
	return structured(FiledTask{Project: a.Project, RequestID: id, Duplicate: dup, Note: filedNote}), nil
}

// withFingerprint is description ending with the fingerprint's line,
// unless it holds the fingerprint already: the search finds it there.
func withFingerprint(description, fp string) string {
	if holdsFingerprint(description, fp) {
		return description
	}
	line := fingerprintLinePrefix + fp + fingerprintLineSuffix
	if strings.TrimSpace(description) == "" {
		return line
	}
	return strings.TrimRight(description, "\n") + "\n\n" + line
}

// triageTaskKey is the task key of Gordon task id when it is a cluster
// triage task (its label read from Gordon for a Gordon-only task, from
// Vikunja for any other); any other task is refused the same whether or
// not it exists, so the identity learns nothing of other tasks.
func (s *Server) triageTaskKey(ctx context.Context, id int64) (int64, *toolError) {
	refused := fail(ResultRefused, "task %d is no cluster triage task", id)
	row, err := s.reads.Store.TaskByID(ctx, id)
	switch {
	case errors.Is(err, store.ErrNoTask):
		return 0, refused
	case err != nil:
		return 0, s.unavailable("task row", err)
	case row.VikunjaID == store.NoVikunjaID:
		labelled, err := s.reads.Store.HasTaskLabel(ctx, id, route.ClusterTriageLabel)
		switch {
		case err != nil:
			return 0, s.unavailable("task labels", err)
		case !labelled:
			return 0, refused
		}
		return row.Key, nil
	}
	t, err := s.reads.Vikunja.Task(ctx, row.VikunjaID)
	switch {
	case upstream.ClassOf(err) == upstream.NotFound:
		return 0, refused
	case err != nil:
		return 0, s.unavailable("task", err)
	}
	if !isTriageTask(t, "") {
		return 0, refused
	}
	return row.VikunjaID, nil
}
