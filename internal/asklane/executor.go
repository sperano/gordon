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
	"github.com/sperano/gordon/internal/mcp"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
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
	// MarkAskDelivered records that an ask is delivered to its Session,
	// so its token is accepted until its reply (a row recorded already
	// is left as it is).
	MarkAskDelivered(ctx context.Context, d store.AskDelivery) error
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
	// Tokens mints the token of each ask's turn, which the Session pulls
	// from the session store's ask-token route and reads the task with
	// through Gordon's MCP server; the message never carries it (nil: no
	// token, and the message has no token line, its first line ending in
	// ':').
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

// AskTokens mints the token of an ask's turn (mcp.Keyring.MintTurn): a
// planning request's planning token, which reads, moves a misfiled task,
// files a task the owner asks for and adds its blocking relation while
// the request is pending, and proposes the task's plan, nothing else
// (planning.go); any other
// ask's own token, tied to the ask (its request key) and accepted only
// while it is delivered and unanswered, which reads every task and
// creates and updates tasks, and sends the owner's commands when it names
// the Session's agent.
type AskTokens interface {
	MintTurn(t mcp.Turn) (string, error)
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
	// value is the action's value; request is the ask's request key, the
	// value's part after the task (route.AskValue).
	id, key, value, request string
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
	_, request, _ := strings.Cut(a.Value, "/")
	return ask{spec: spec, session: name, id: "gordon/" + a.Value, key: ReplyKey(name, a.Value), value: a.Value,
		request: request, plan: spec.PlanRequest}, nil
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
