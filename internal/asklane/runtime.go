// Package asklane is the ask lane's dispatch target: it posts an owner's
// message to its project's warm Kelos Session and records the Session's
// reply in the task's transcript. The Session scales to zero on its own
// (its idle policy suspends it); Gordon asks the Session controller to
// resume it when a message comes, and talks to the Session runtime in
// its pod over an exec stream, as `kelos session connect` does.
package asklane

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
)

// The Session runtime's client: the agent container runs it, and it
// bridges its stdio to the runtime (kelos cmd/kelos-session-runtime).
const (
	AgentContainer = "kelos-agent"
	runtimeClient  = "/kelos/bin/kelos-session-runtime"
)

// RuntimeCommand is the exec command that connects to the runtime.
var RuntimeCommand = []string{runtimeClient, "client"}

// Runtime event types Gordon reads (kelos sessionruntime protocol.go).
const (
	evHistoryEnd     = "history.end"
	evUserMessage    = "user.message"
	evMessageRemoved = "user.message.removed"
	evTurnStarted    = "turn.started"
	evDelta          = "assistant.delta"
	evAssistant      = "assistant.message"
	evTurnCompleted  = "turn.completed"
	evError          = "error"
)

// Runtime request types Gordon sends.
const (
	reqSubscribe = "subscribe"
	reqMessage   = "message"
	reqInterrupt = "interrupt"
)

// Turn statuses: a turn.completed's status.
const (
	StatusCompleted   = "completed"
	StatusInterrupted = "interrupted"
	// StatusRemoved is Gordon's: the pending message was removed before
	// its turn started.
	StatusRemoved = "removed"
)

// commandGuard leads a message whose text would otherwise start with a
// command: the deployed runtime (Kelos 0.64) takes a text starting with
// "!", "/goal" or "/loop" as a Session command, and Claude Code takes any
// other "/" text as one of its own (a "/clear" would wipe the
// conversation). The runtime passes every other text on as it is: it has
// no "/queue" prefix to strip, so Gordon sends none. Gordon posts only to
// an idle Session, so a message is never steered into a turn under way.
const commandGuard = "The owner's message, quoted as text, not a command:\n\n"

// plainTurn is text as the runtime must receive it to take it as a plain
// new turn: unchanged, or after commandGuard when it starts, past leading
// white space, with "/" or "!".
func plainTurn(text string) string {
	if t := strings.TrimLeftFunc(text, unicode.IsSpace); strings.HasPrefix(t, "/") || strings.HasPrefix(t, "!") {
		return commandGuard + text
	}
	return text
}

// event is one runtime event, the fields Gordon reads.
type event struct {
	Type      string     `json:"type"`
	RequestID string     `json:"requestId,omitempty"`
	TurnID    string     `json:"turnId,omitempty"`
	Text      string     `json:"text,omitempty"`
	Status    string     `json:"status,omitempty"`
	Timestamp *time.Time `json:"timestamp,omitempty"`
}

// request is one client request.
type request struct {
	Type          string `json:"type"`
	RequestID     string `json:"requestId,omitempty"`
	Text          string `json:"text,omitempty"`
	HistoryBounds bool   `json:"historyBounds,omitempty"`
}

// turn is one conversation turn, as its events tell it.
type turn struct {
	id        string
	requestID string
	// at is when the runtime recorded its message (nil when unknown).
	at        *time.Time
	started   bool
	completed bool
	status    string
	replies   []string
	// partial is the text block under way: its deltas since the turn's
	// last assistant message, which ends the block with its whole text.
	partial strings.Builder
}

// reply is the turn's text: its assistant messages, in order.
func (t *turn) reply() string { return strings.Join(t.replies, "\n\n") }

// draft is the turn's text so far: its assistant messages, then the
// block still streaming, joined as reply joins them. Once the turn has
// completed it is the reply: an interrupted turn's unfinished block is
// not part of what is recorded, so the draft drops it too.
func (t *turn) draft() string {
	if t.completed || t.partial.Len() == 0 {
		return t.reply()
	}
	return strings.Join(append(append([]string(nil), t.replies...), t.partial.String()), "\n\n")
}

// conversation is the Session's turns, from its retained journal and
// what happens next.
type conversation struct {
	turns map[string]*turn
	// order is the turns in their first event's order.
	order []string
	// rejected is the error the runtime gave a request, by request id.
	rejected map[string]string
}

func newConversation() *conversation {
	return &conversation{turns: map[string]*turn{}, rejected: map[string]string{}}
}

func (c *conversation) turn(id string) *turn {
	t := c.turns[id]
	if t == nil {
		t = &turn{id: id}
		c.turns[id] = t
		c.order = append(c.order, id)
	}
	return t
}

// apply records one event.
func (c *conversation) apply(e event) {
	if e.Type == evError {
		if e.RequestID != "" {
			c.rejected[e.RequestID] = e.Text
		}
		return
	}
	if e.TurnID == "" {
		return
	}
	t := c.turn(e.TurnID)
	switch e.Type {
	case evUserMessage:
		t.requestID, t.at = e.RequestID, e.Timestamp
	case evTurnStarted:
		t.started = true
	case evDelta:
		t.partial.WriteString(e.Text)
	case evAssistant:
		t.partial.Reset()
		if e.Text != "" {
			t.replies = append(t.replies, e.Text)
		}
	case evTurnCompleted:
		t.completed, t.status = true, e.Status
	case evMessageRemoved:
		t.completed, t.status = true, StatusRemoved
	}
}

// byRequest is the turn of the message sent with that request id, nil
// when the runtime has none.
func (c *conversation) byRequest(id string) *turn {
	for _, tid := range c.order {
		if t := c.turns[tid]; t.requestID == id {
			return t
		}
	}
	return nil
}

// blocker is the first turn under way or waiting, in the journal's
// order, nil when there is none: a new message would join it (the
// runtime merges pending messages) instead of being its own turn.
func (c *conversation) blocker() *turn {
	for _, tid := range c.order {
		if t := c.turns[tid]; !t.completed {
			return t
		}
	}
	return nil
}

// waiting is why an ask whose turn t has not ended is still waiting:
// its turn running, or waiting to start behind the turn under way.
func (c *conversation) waiting(t *turn) error {
	if !t.started {
		if b := c.blocker(); b != nil && b != t {
			return reasonError{errRunning, t.describe() + " behind " + b.describe()}
		}
	}
	return reasonError{errRunning, t.describe()}
}

// describe names the turn for a deferral reason: its id, the request
// that posted its message, whether it started, and when the runtime
// recorded the message. It holds no text of the message.
func (t *turn) describe() string {
	parts := []string{}
	if t.requestID != "" {
		parts = append(parts, "request "+t.requestID)
	}
	state := "waiting to start"
	if t.started {
		state = "running"
	}
	parts = append(parts, state)
	if t.at != nil {
		parts = append(parts, "message at "+t.at.UTC().Format(time.RFC3339))
	}
	return "turn " + t.id + " (" + strings.Join(parts, ", ") + ")"
}

// reasonError is a deferral reason with what it is about: the turn an
// ask waits for or behind. A value, so two equal reasons compare equal.
type reasonError struct {
	reason error
	detail string
}

func (e reasonError) Error() string { return e.reason.Error() + ": " + e.detail }
func (e reasonError) Unwrap() error { return e.reason }

// runtime is a connection to the Session runtime: requests are JSON
// lines on its stdin, events JSON lines on its stdout.
type runtime struct {
	dec  *json.Decoder
	enc  *json.Encoder
	conv *conversation
}

func newRuntime(rw io.ReadWriter) *runtime {
	return &runtime{dec: json.NewDecoder(rw), enc: json.NewEncoder(rw), conv: newConversation()}
}

// errEnded is a runtime stream that ended while Gordon still read it.
var errEnded = errors.New("session runtime stream ended")

// next reads and applies one event.
func (r *runtime) next() (event, error) {
	var e event
	if err := r.dec.Decode(&e); err != nil {
		if errors.Is(err, io.EOF) {
			return e, errEnded
		}
		return e, fmt.Errorf("reading the session runtime: %w", err)
	}
	r.conv.apply(e)
	return e, nil
}

// replay subscribes from the journal's start and reads its retained
// events, up to the end of the history.
func (r *runtime) replay() error {
	if err := r.enc.Encode(request{Type: reqSubscribe, HistoryBounds: true}); err != nil {
		return fmt.Errorf("subscribing to the session runtime: %w", err)
	}
	for {
		e, err := r.next()
		if err != nil {
			return err
		}
		if e.Type == evHistoryEnd {
			return nil
		}
	}
}

// ErrRejected is a message the runtime refused.
var ErrRejected = errors.New("session runtime refused the message")

// send posts text as its own turn under request id, and reads until the
// runtime records it.
func (r *runtime) send(id, text string) (*turn, error) {
	if err := r.enc.Encode(request{Type: reqMessage, RequestID: id, Text: plainTurn(text)}); err != nil {
		return nil, fmt.Errorf("sending to the session runtime: %w", err)
	}
	for {
		if t := r.conv.byRequest(id); t != nil {
			return t, nil
		}
		if msg, ok := r.conv.rejected[id]; ok {
			return nil, fmt.Errorf("%w: %s", ErrRejected, msg)
		}
		if _, err := r.next(); err != nil {
			return nil, err
		}
	}
}

// interrupt asks the runtime to stop the turn under way.
func (r *runtime) interrupt(id string) error {
	if err := r.enc.Encode(request{Type: reqInterrupt, RequestID: id}); err != nil {
		return fmt.Errorf("interrupting the session turn: %w", err)
	}
	return nil
}
