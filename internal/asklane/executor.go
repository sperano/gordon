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
	// RecordAskReply records a reply and, with it, the status change
	// then (nil for none); ChangeTaskStatus writes a status change.
	RecordAskReply(ctx context.Context, e store.TranscriptEntry, then *route.StatusChange) error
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
}

// AskTokens mints a task's ask token: it reads the task and the tasks
// related to it, and creates and updates tasks from it (mcp.Keyring).
// MintAskAs's token names the ask Session's agent too, which sends the
// owner's commands for the asked task; it fails on an agent that is no
// agent name, which MintAsk's token, without them, then stands in for.
type AskTokens interface {
	MintAsk(task int64) string
	MintAskAs(task int64, agent string) (string, error)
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
	return ask{spec: spec, session: name, id: "gordon/" + a.Value, key: ReplyKey(name, a.Value), value: a.Value}, nil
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
	if err := e.markRunning(ctx, q); err != nil {
		return err
	}
	if err := e.replacing(ctx, q); err != nil {
		return e.noteHold(ctx, q, err)
	}
	s, err := e.ready(ctx, q.session)
	if err != nil {
		return e.noteHold(ctx, q, e.absent(ctx, q, err))
	}
	return e.noteHold(ctx, q, e.converse(ctx, string(a.Target), e.fromTemplate(q, s), s))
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

// converse posts the message unless the runtime has it already, waits
// for its turn's end and records the reply. The lock covers the journal
// check and the send (a check-then-act), both bounded by the attempt's
// wait, which also bounds the wait for the lock: a wait that runs out
// before the lock is taken has posted nothing.
func (e *Executor) converse(ctx context.Context, target string, q ask, s kelos.Session) error {
	waitCtx, cancel := context.WithDeadline(ctx, e.waitUntil(ctx))
	defer cancel()
	stream, err := e.Dial(waitCtx, s.Status.PodName)
	if err != nil {
		return e.waitErr(waitCtx, fmt.Errorf("connecting to session %s: %w", q.session, err),
			held(errNoTime, "Gordon could not reach Session %s in time.", q.session))
	}
	defer stream.Close() //nolint:errcheck // the turn's outcome is read already
	rt := newRuntime(stream)
	locked := false
	var t *turn
	err = e.Store.WithTargetLock(waitCtx, target, func(context.Context) error {
		locked = true
		if err := e.stillCurrent(ctx, q, s); err != nil {
			return err
		}
		var err error
		if t, err = e.post(ctx, waitCtx, rt, q, s.Status.PodName); err != nil {
			return err
		}
		if err := e.noteDelivered(ctx, q); err != nil {
			return err
		}
		if err := e.recordOwner(ctx, q); err != nil {
			return err
		}
		if err := e.await(waitCtx, rt, t, q); err != nil {
			return err
		}
		return e.record(ctx, q, t)
	})
	if err != nil && !locked {
		return e.waitErr(waitCtx, fmt.Errorf("locking session %s: %w", q.session, err),
			held(errNoTime, "Gordon could not lock Session %s in time: another ask holds it.", q.session))
	}
	if t == nil {
		if errors.Is(err, errBusy) {
			// The journal was read: another turn holds the ask back.
			return err
		}
		// Out of time before the journal told where the ask stands.
		return e.waitErr(waitCtx, err,
			held(errNoReplay, "Gordon could not read Session %s's journal in time.", q.session))
	}
	return e.waitErr(waitCtx, err, rt.conv.waiting(t))
}

// post finds the message in the runtime's journal, or posts it when the
// Session (its pod pod) has no other turn under way or waiting, after
// its refresh command when it has one.
func (e *Executor) post(ctx, waitCtx context.Context, rt *runtime, q ask, pod string) (*turn, error) {
	if err := rt.replay(); err != nil {
		return nil, err
	}
	if t := rt.conv.byRequest(q.id); t != nil {
		return t, nil
	}
	if b := rt.conv.blocker(); b != nil {
		return nil, held(outcome.Deferred(reasonError{errBusy, b.describe()}, LimitSession, e.BusyDelay),
			"Session %s is busy with another turn.", q.session)
	}
	if err := e.refresh(ctx, waitCtx, q, pod); err != nil {
		return nil, err
	}
	if q.global {
		return rt.send(q.id, GlobalMessage(q.spec.Task, q.spec.Text))
	}
	return rt.send(q.id, Message(q.spec, q.spec.Task, e.askToken(q.spec.Task, q.spec.Variant)))
}

// await reads until t ends, interrupting it once it runs past its
// timeout, and saves the reply's draft as its text comes.
func (e *Executor) await(ctx context.Context, rt *runtime, t *turn, q ask) error {
	d := &drafter{e: e, q: q, t: t}
	d.save(ctx, true, nil)
	interrupted := false
	for !t.completed {
		if !interrupted && t.started && e.overdue(t, q.spec.TurnTimeoutSeconds) {
			if err := rt.interrupt(q.id + "/interrupt"); err != nil {
				return err
			}
			interrupted = true
		}
		ev, err := rt.next()
		if err != nil {
			return err
		}
		if ev.TurnID == t.id && !t.completed && (ev.Type == evDelta || ev.Type == evAssistant) {
			d.save(ctx, ev.Type == evAssistant, ev.Timestamp)
		}
	}
	return nil
}

// overdue reports a turn running past the ask's timeout.
func (e *Executor) overdue(t *turn, timeoutSeconds int) bool {
	return t.at != nil && timeoutSeconds > 0 &&
		e.now().Sub(*t.at) > time.Duration(timeoutSeconds)*time.Second
}

// waitErr defers an ask whose wait ran out, as reason (its turn still
// going, or no time left to connect; a held reason holds the deferral);
// any other error is returned as is.
func (e *Executor) waitErr(waitCtx context.Context, err, reason error) error {
	if waitCtx.Err() == nil {
		return err
	}
	if h, ok := reason.(heldError); ok {
		return heldError{err: outcome.Deferred(h.err, "", e.BusyDelay), notice: h.notice}
	}
	return outcome.Deferred(reason, "", e.BusyDelay)
}

// record appends the turn's reply to the task's transcript; a turn that
// said nothing gets a note with its end.
func (e *Executor) record(ctx context.Context, q ask, t *turn) error {
	detail, body := ReplyDetail, t.reply()
	if t.status != StatusCompleted {
		detail += " " + t.status
	}
	if body == "" {
		body = fmt.Sprintf("(no reply: the session's turn ended %s)", t.status)
	}
	return e.Store.RecordAskReply(ctx, store.TranscriptEntry{TaskID: q.spec.Task, Key: q.key,
		Source: store.SourceGordon, Kind: store.KindAgentReply, Author: q.spec.Variant, Detail: detail,
		Ref: q.session, Body: body}, answered(q))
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

// Message is what the Session receives for an ask: the task it is about,
// by its Gordon id gordonID (the task_id of Gordon's MCP tools), the ask
// token that reads it (when there is one), then the owner's text.
//
// A project chat's ask (spec.Chat) is about no task: its header names the
// project and its chat task, whose thread holds the earlier turns.
func Message(spec route.AskSpec, gordonID int64, token string) string {
	header := fmt.Sprintf("Ask from the owner on Gordon task %d %q (project %s)", gordonID, spec.Title, spec.Project)
	if spec.Chat {
		header = fmt.Sprintf("Message from the owner in project %s's chat, about no task in particular: the thread "+
			"of Gordon task %d, whose earlier turns read_transcript reads", spec.Project, gordonID)
	}
	if token == "" {
		return header + ":\n\n" + spec.Text
	}
	return fmt.Sprintf("%s.\nRead it with the gordon MCP tools (task_id %d), with this ask's token as "+
		"`Authorization: Bearer %s`\n\n%s", header, gordonID, token, spec.Text)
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
