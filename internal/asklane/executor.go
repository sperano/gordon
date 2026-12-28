package asklane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/session"
	"github.com/sperano/gordon/internal/store"
)

// LimitSession is the deferred_total limit label of an ask held back
// by its Session: busy with another turn, or not ready yet.
const LimitSession = "session"

// Defaults of the turn wait.
const (
	// DefaultMaxWait is the longest one attempt waits for the turn's
	// end before handing the action back, to look again later.
	DefaultMaxWait = 45 * time.Second
	// DefaultMargin is what an attempt leaves of its deadline for
	// recording its outcome.
	DefaultMargin = 10 * time.Second
)

// Kelos reads and resumes Sessions.
type Kelos interface {
	GetSession(ctx context.Context, name string) (kelos.Session, error)
	RequestResume(ctx context.Context, s kelos.Session, value string) error
	AcknowledgeResume(ctx context.Context, s kelos.Session) error
}

// Stream is a connection to a Session runtime: its client's stdio.
type Stream interface {
	io.ReadWriter
	Close() error
}

// Dialer connects to the runtime in a Session's pod; the stream lives
// until ctx ends or it is closed.
type Dialer func(ctx context.Context, pod string) (Stream, error)

// Store is where the executor serializes its writes to one Session and
// records replies.
type Store interface {
	WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error
	// RecordAskReply records a reply and, with it, what then does to
	// its task (nil for nothing); ChangeTaskStatus writes a status change.
	RecordAskReply(ctx context.Context, e store.TranscriptEntry, then *store.AskAnswer) error
	ChangeTaskStatus(ctx context.Context, c route.StatusChange) error
	// RecordKeyedEntry records a hold notice unless its key is recorded
	// already; LastKeyedEntry reads a task's latest entry whose key
	// starts with a prefix (the zero entry without one).
	RecordKeyedEntry(ctx context.Context, e store.TranscriptEntry) error
	LastKeyedEntry(ctx context.Context, task int64, prefix string) (store.TranscriptEntry, error)
	TranscriptKeyRecorded(ctx context.Context, key string) (bool, error)
	// SaveAskDraft replaces an ask's draft: its reply so far, which the
	// web thread shows while the turn runs (RecordAskReply deletes it).
	SaveAskDraft(ctx context.Context, d store.AskDraft) error
	// TaskByID is the row of the task of Gordon id id, which the message
	// names; store.ErrNoTask when it has no row yet.
	TaskByID(ctx context.Context, id int64) (store.TaskRow, error)
	// GlobalChatTask is the global chat task's Gordon id
	// (store.ErrNoGlobalChat without one).
	GlobalChatTask(ctx context.Context) (int64, error)
	// PlanStore settles planning requests (planning.go).
	PlanStore
}

// Executor performs ask-session actions: it resumes the Session when
// its idle policy suspended it, posts the message as its own turn once
// no other turn is under way, waits for the turn's end and records its
// reply. Each attempt is idempotent: the message's request id finds it
// in the runtime's journal, so a resend never posts it twice. While the
// Session resumes, is busy or the turn still runs, the action is
// deferred (no attempt counted) and looked at again after BusyDelay.
// An ask held back (its Session missing, failed, suspended by its
// spec, resuming, not ready or busy, or a wait run out) records a hold notice in the task's thread naming why, each time the
// reason changes, and, once it reaches the Session, a notice that the
// hold is over. A chat (a chat-session action) is an ask on the global
// chat task, to the global Session: its thread is that task's. When
// Gordon owns the global Session (Global), a chat is also held while
// the Session is replaced, and runs the template's refresh first.
type Executor struct {
	Kelos Kelos
	Dial  Dialer
	Store Store
	// BusyDelay is how long a deferred ask waits.
	BusyDelay time.Duration
	// MaxWait and Margin bound one attempt's wait for the turn
	// (DefaultMaxWait and DefaultMargin when zero).
	MaxWait, Margin time.Duration
	// DraftInterval is the shortest time between two draft writes while
	// a text block streams (DefaultDraftInterval when zero).
	DraftInterval time.Duration
	// Now is the clock a turn's age is measured on; NewID makes a resume
	// request's value.
	Now   func() time.Time
	NewID func() string
	// Tokens mints the ask token each message carries, which the Session
	// reads the task with through Gordon's MCP server (nil: no token, and
	// the message names none).
	Tokens AskTokens
	// Author is the hold notices' author, Gordon's service user
	// (policy service_user).
	Author string
	// Owner is the author of the owner message of a chat sent on no
	// task, which the executor records (the owner's user).
	Owner string
	// Global is the global Session's lifecycle when Gordon owns it (nil:
	// the Session is deployed with Kelos).
	Global *GlobalLifecycle
	// Log receives the failed draft writes (nil: discarded).
	Log *slog.Logger
	// OnDemand creates the on-demand Sessions an ask finds missing (nil:
	// none is).
	OnDemand *OnDemand
	// PlanRuns reports a project whose planning requests a busy Session
	// hands to a plan run (planrun.go; profile.Config.PlanRuns); nil: none
	// does.
	PlanRuns func(project string) bool
}

// AskTokens mints a task's ask token: it reads the task and the tasks
// related to it, and creates and updates tasks from it (mcp.Keyring).
// MintAskAs's token names the ask Session's agent too, which sends the
// owner's commands for the asked task; it fails on an agent that is no
// agent name, which MintAsk's token, without them, then stands in for.
type AskTokens interface {
	MintAsk(task int64) string
	MintAskAs(task int64, agent string) (string, error)
	// MintPlan is a planning request's token (planning.go): it reads and
	// proposes the task's plan, nothing else.
	MintPlan(task int64, agent, request string) (string, error)
}

// Errors an ask is deferred or retried with.
var (
	errResuming = errors.New("session resuming after idle suspension")
	errNotReady = errors.New("session not ready")
	errBusy     = errors.New("session busy with another turn")
	errRunning  = errors.New("turn still running")
	errNoTime   = errors.New("no time left to reach the session")
	// errNoSession reads "session <name> not found".
	errNoSession = errors.New("not found")
	errNoReplay  = errors.New("session journal not read in time")
)

// ask is a decoded ask-session or chat-session action.
type ask struct {
	// spec is the ask; a chat's names its text, variant and timeout, and
	// the global chat task once it is read (globalTask).
	spec route.AskSpec
	// global is a chat, to the global Session; untasked a chat sent on no
	// task (route.ChatSpec.Task 0), whose owner message the executor
	// records.
	global, untasked bool
	session          string
	// id is the message's request id; key is the reply's transcript key;
	// value is the action's value.
	id, key, value string
	// askTask reports the task in ask mode (status.go), read before the
	// message is posted.
	askTask bool
	// plan is a planning request's key (route.AskSpec.PlanRequest), ""
	// for any other ask (planning.go).
	plan string
	// refresh is the command run in the Session pod before the message
	// is posted (a chat to a Session Gordon created from a template).
	refresh []string
}

// GlobalChatKeyPrefix starts the transcript keys of a chat sent on no
// task: its owner message's and its reply's (the keys its entries had in
// global_chat_entries, which the migration copied as they were).
const GlobalChatKeyPrefix = "global-chat/"

func parseAsk(a action.Action) (ask, error) {
	if a.Kind == action.ChatSession {
		return parseChat(a)
	}
	var spec route.AskSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil {
		return ask{}, fmt.Errorf("ask detail: %w", err)
	}
	_, name, ok := strings.Cut(strings.TrimPrefix(string(a.Target), "kelos-session/"), "/")
	if !ok || name == "" || spec.Task <= 0 || a.Value == "" {
		return ask{}, fmt.Errorf("ask %q: no session, task or value", a.Key)
	}
	return ask{spec: spec, session: name, id: "gordon/" + a.Value, key: ReplyKey(name, a.Value), value: a.Value,
		plan: spec.PlanRequest}, nil
}

func parseChat(a action.Action) (ask, error) {
	var spec route.ChatSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil {
		return ask{}, fmt.Errorf("chat detail: %w", err)
	}
	_, name, ok := strings.Cut(strings.TrimPrefix(string(a.Target), "kelos-session/"), "/")
	if !ok || name == "" || spec.Text == "" || spec.Variant == "" || a.Value == "" {
		return ask{}, fmt.Errorf("chat %q: no session, text, variant or value", a.Key)
	}
	q := ask{spec: route.AskSpec{Task: spec.Task, Text: spec.Text, Variant: spec.Variant,
		TurnTimeoutSeconds: spec.TurnTimeoutSeconds}, global: true, untasked: spec.Task == 0, session: name,
		id: "gordon/global/" + a.Value, key: ReplyKey(name, a.Value), value: a.Value}
	if q.untasked {
		q.key = GlobalChatKeyPrefix + a.Value + "/assistant"
	}
	return q, nil
}

// ReplyKey is the transcript key of an ask's reply.
func ReplyKey(session, value string) string { return "ask/" + session + "/" + value }

// Execute posts the ask and records its reply; see Executor.
func (e *Executor) Execute(ctx context.Context, a action.Action) error {
	q, err := parseAsk(a)
	if err != nil {
		return outcome.Permanent(err)
	}
	done, err := e.recorded(ctx, q)
	if err != nil || done {
		return err
	}
	if q, err = e.task(ctx, q); err != nil {
		return err
	}
	if err := e.planRunHold(ctx, q); err != nil {
		return e.noteHold(ctx, q, err)
	}
	if err := e.markRunning(ctx, q); err != nil {
		return err
	}
	if err := e.replacing(ctx, q); err != nil {
		return e.noteHold(ctx, q, err)
	}
	s, err := e.ready(ctx, q.session)
	if err != nil {
		return e.noteUnready(ctx, q, e.absent(ctx, q, err))
	}
	return planDone(e.noteHold(ctx, q, e.converse(ctx, string(a.Target), e.fromTemplate(q, s), s)))
}

// task reads the row of q's task, and the global chat task of a chat
// sent on no task.
func (e *Executor) task(ctx context.Context, q ask) (ask, error) {
	if !q.untasked {
		row, err := e.taskRow(ctx, q.spec.Task)
		q.askTask = !q.global && row.Mode == store.ModeAsk
		return q, err
	}
	id, err := e.Store.GlobalChatTask(ctx)
	if err != nil {
		return q, fmt.Errorf("reading the global chat task: %w", err)
	}
	q.spec.Task = id
	return q, nil
}

// taskRow is the row of the task of Gordon id task, which the message
// names so the Session reads the task through Gordon's MCP tools. A
// task without a row fails the attempt, retried.
func (e *Executor) taskRow(ctx context.Context, task int64) (store.TaskRow, error) {
	row, err := e.Store.TaskByID(ctx, task)
	if errors.Is(err, store.ErrNoTask) {
		return row, fmt.Errorf("task %d has no Gordon row yet", task)
	}
	if err != nil {
		return row, fmt.Errorf("reading task %d: %w", task, err)
	}
	return row, nil
}

// Recover reports an ask whose reply is recorded; any other ask is
// executed again, which finds a message already posted.
func (e *Executor) Recover(ctx context.Context, a action.Action) (bool, error) {
	q, err := parseAsk(a)
	if err != nil {
		return false, outcome.Permanent(err)
	}
	return e.recorded(ctx, q)
}

func (e *Executor) recorded(ctx context.Context, q ask) (bool, error) {
	return e.Store.TranscriptKeyRecorded(ctx, q.key)
}

// recordOwner records the owner message of a chat sent on no task in
// the global chat task's thread, as a command records an ask's.
func (e *Executor) recordOwner(ctx context.Context, q ask) error {
	if !q.untasked {
		return nil
	}
	return e.Store.RecordKeyedEntry(ctx, store.TranscriptEntry{TaskID: q.spec.Task,
		Key: GlobalChatKeyPrefix + q.value + "/owner", Source: store.SourceGordon, Kind: store.KindOwnerMessage,
		Author: e.Owner, Detail: ReplyDetail, Body: q.spec.Text})
}

// ready returns the Session once its pod runs: an idle-suspended one is
// asked to resume and the ask deferred, a pending resume is
// acknowledged.
func (e *Executor) ready(ctx context.Context, name string) (kelos.Session, error) {
	s, err := e.Kelos.GetSession(ctx, name)
	switch {
	case kelos.IsNotFound(err):
		return s, held(fmt.Errorf("session %s %w", name, errNoSession), "Session %s does not exist.", name)
	case err != nil:
		return s, err
	case s.Metadata.DeletionTimestamp != "":
		return s, e.going(name, s)
	case s.SuspendedBySpec():
		return s, held(fmt.Errorf("session %s is suspended by its spec", name),
			"Session %s is suspended by its spec (the owner's switch; Gordon does not resume it).", name)
	case s.IdleSuspended():
		// An acknowledged request is an earlier resume, done: this
		// suspension needs a request of its own.
		if s.ResumeRequest() == "" || s.ResumeAcknowledged() {
			if err := e.Kelos.RequestResume(ctx, s, e.newID()); err != nil {
				return s, e.patchErr(err, "requesting session %s resume: %w", name)
			}
		}
		return s, e.resuming(name)
	case s.Status.Phase == kelos.SessionFailed:
		return s, held(fmt.Errorf("session %s failed: %s", name, s.Status.Message), "Session %s failed.%s", name,
			sessionMessage(s))
	case s.Status.Phase != kelos.SessionReady || s.Status.PodName == "":
		return s, held(outcome.Deferred(errNotReady, LimitSession, e.BusyDelay), "%s", notReadyHold(name, s))
	}
	if s.ResumeRequest() != "" && !s.ResumeAcknowledged() {
		if err := e.Kelos.AcknowledgeResume(ctx, s); err != nil {
			return s, e.patchErr(err, "acknowledging session %s resume: %w", name)
		}
	}
	return s, nil
}

// resuming defers an ask while Session name resumes.
func (e *Executor) resuming(name string) error {
	return held(outcome.Deferred(errResuming, LimitSession, e.BusyDelay),
		"Session %s is resuming after its idle suspension.", name)
}

// patchErr defers an ask whose resume write lost a race (the Session
// changed since it was read: another ask, the controller), to read it
// again; any other failure is wrapped with format.
func (e *Executor) patchErr(err error, format, name string) error {
	if kelos.IsConflict(err) {
		return e.resuming(name)
	}
	return fmt.Errorf(format, name, err)
}

// ReplyDetail is an ask reply entry's detail; a turn that did not
// complete adds its status ("ask interrupted", "ask failed").
const ReplyDetail = "ask"

// askToken is the ask token of Gordon task task for the Session of
// agent, "" without Tokens: one without the agent when agent is no agent
// name (it reads and writes as before, but sends no owner's command).
func (e *Executor) askToken(task int64, agent string) string {
	if e.Tokens == nil {
		return ""
	}
	if token, err := e.Tokens.MintAskAs(task, agent); err == nil {
		return token
	}
	return e.Tokens.MintAsk(task)
}

// askHeader opens every ask's message, a project chat's included: the
// Session's UserPromptSubmit hook (Hollingsworth's ask_token.py) reads the
// ask token only after a first line opening `Ask from the owner on Gordon
// task <id> "` (DEPLOYMENT.md "Ask token").
const askHeader = "Ask from the owner on Gordon task %d %q (project %s)"

// chatHeader follows askHeader in a project chat's message.
const chatHeader = ", sent in the project's chat, about no task in particular: this task is the chat's " +
	"thread, whose earlier turns read_transcript reads"

// conversationLine is the third line of a task's ask (not a project
// chat's) carrying a token: the task's Claude Code session id
// (session.ID), under which the Session runs the turn in the task's own
// conversation, resumed from and uploaded to Gordon's session store with
// the ask token (DEPLOYMENT.md "Ask conversations").
const conversationLine = "This task's conversation is Claude Code session %s, which its runs resume too."

// askFirstPrompt follows the header of an ask-first task's first ask
// (route.AskSpec.AskFirst): the owner wrote the text that follows to
// create the task, and the Session answers it or proposes a plan as
// subtasks the owner approves, never deciding anything itself.
const askFirstPrompt = "The owner created this task from the text below and asked you first. If it is a question, " +
	"answer it. If it asks for work, propose an implementation plan: file it as proposed subtasks of this task " +
	"with create_subtasks, each with its agent (pick from list_agents), effort, cores and memory, ordered with " +
	"blocked_by, and give your reasoning in your answer. Do not approve, reject or start anything and do not " +
	"close the task: the owner approves and starts the plan, rejects it, or replies to revise it."

// Message is what the Session receives for an ask: the task it is about,
// by its Gordon id gordonID (the task_id of Gordon's MCP tools), the ask
// token that reads it (when there is one), the task's conversation (with
// a token), an ask-first task's first ask its instructions
// (askFirstPrompt), a planning request its own (route.PlanText), then the
// owner's text.
//
// A project chat's ask (spec.Chat) is about no task: its header goes on to
// say so, naming the chat task as the thread that holds the earlier turns,
// and it names no conversation (the chat keeps the Session's shared one).
// It still opens like every ask's (askHeader): the Session's hook hands the
// token to its gordon MCP server only from a first line opening so.
func Message(spec route.AskSpec, gordonID int64, token string) string {
	header := fmt.Sprintf(askHeader, gordonID, spec.Title, spec.Project)
	if spec.Chat {
		header += chatHeader
	}
	text := spec.Text
	switch {
	case spec.PlanRequest != "":
		text = route.PlanText(text)
	case spec.AskFirst:
		text = askFirstPrompt + "\n\n" + text
	}
	if token == "" {
		return header + ":\n\n" + text
	}
	msg := fmt.Sprintf("%s.\nRead it with the gordon MCP tools (task_id %d), with this ask's token as "+
		"`Authorization: Bearer %s`", header, gordonID, token)
	if !spec.Chat {
		msg += "\n" + fmt.Sprintf(conversationLine, session.ID(gordonID))
	}
	return msg + "\n\n" + text
}

// GlobalMessage is what the global Session receives for a chat: the
// global chat task whose thread it is, by its Gordon id gordonID (the
// task_id its MCP tools read the earlier turns with), then the owner's
// text.
func GlobalMessage(gordonID int64, text string) string {
	return fmt.Sprintf("Message from the owner in Gordon's global chat, the thread of Gordon task %d: read its "+
		"earlier turns with the gordon MCP tool read_transcript (task_id %d).\n\n%s", gordonID, gordonID, text)
}

// waitUntil is when this attempt stops waiting for the turn. It is on
// the real clock, which ctx's deadline is on.
func (e *Executor) waitUntil(ctx context.Context) time.Time {
	d, ok := ctx.Deadline()
	return waitDeadline(time.Now(), d, ok, e.MaxWait, e.Margin)
}

// waitDeadline is now plus maxWait, clipped to margin before deadline
// when the attempt has one; a zero maxWait or margin takes its default.
func waitDeadline(now, deadline time.Time, hasDeadline bool, maxWait, margin time.Duration) time.Time {
	if maxWait <= 0 {
		maxWait = DefaultMaxWait
	}
	if margin <= 0 {
		margin = DefaultMargin
	}
	until := now.Add(maxWait)
	if hasDeadline && deadline.Add(-margin).Before(until) {
		until = deadline.Add(-margin)
	}
	return until
}

func (e *Executor) now() time.Time {
	if e.Now == nil {
		return time.Now()
	}
	return e.Now()
}

func (e *Executor) newID() string {
	if e.NewID == nil {
		return uuid.NewString()
	}
	return e.NewID()
}
