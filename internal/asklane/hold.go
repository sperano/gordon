package asklane

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// Hold notice details: a notice naming why an ask waits, and the one
// saying it reached its Session after a hold.
const (
	HoldDetail      = "ask-held"
	DeliveredDetail = "ask-delivered"
)

// deliveredKey ends the key of an ask's delivered notice.
const deliveredKey = "delivered"

// MaxSessionMessage bounds the runes of a Session's status message a
// hold notice quotes.
const MaxSessionMessage = 500

// heldError is an ask's deferral or failure (err) that its task's
// thread is told about: notice is the hold notice's text. Execute
// returns err without it (noteHold).
type heldError struct {
	err    error
	notice string
}

func (e heldError) Error() string { return e.err.Error() }
func (e heldError) Unwrap() error { return e.err }

// held marks err as holding the ask back, for the reason text.
func held(err error, format string, args ...any) error {
	return heldError{err: err, notice: "The ask is held: " + fmt.Sprintf(format, args...)}
}

// notReadyHold is the hold text of Session s (named name), not ready:
// its phase, whether it has a pod, and its status message when it has
// one.
func notReadyHold(name string, s kelos.Session) string {
	phase := s.Status.Phase
	if phase == "" {
		phase = "none yet"
	}
	text := fmt.Sprintf("Session %s is not ready (phase %s", name, phase)
	if s.Status.PodName == "" {
		text += ", no pod"
	}
	return text + ")." + sessionMessage(s)
}

// sessionMessage is " Session message: <message>." for a Session with a
// status message (cut to MaxSessionMessage runes), "" otherwise.
func sessionMessage(s kelos.Session) string {
	m := strings.TrimSpace(s.Status.Message)
	if m == "" {
		return ""
	}
	if r := []rune(m); len(r) > MaxSessionMessage {
		m = string(r[:MaxSessionMessage]) + "…"
	}
	return " Session message: " + strings.TrimSuffix(m, ".") + "."
}

// noteHold records, on a task ask held back by err (a heldError), a
// notice naming why, unless its latest hold notice says so already or
// it reached its Session. It returns err without its notice, joined
// with a failed read or write.
func (e *Executor) noteHold(ctx context.Context, q ask, err error) error {
	h, ok := err.(heldError) //nolint:errorlint // only Execute's own outermost wrapper
	if !ok {
		return err
	}
	if err = h.err; q.global {
		return err
	}
	prefix := store.AskHoldKey(q.session, q.value)
	last, rerr := e.Store.LastKeyedEntry(ctx, q.spec.Task, prefix)
	if rerr != nil {
		return errors.Join(err, fmt.Errorf("reading ask hold notices: %w", rerr))
	}
	body := notice.PlainText(h.notice)
	seq := holdSeq(last.Key, prefix)
	if last.Body == body || seq < 0 {
		return err
	}
	if werr := e.Store.RecordKeyedEntry(ctx, e.holdEntry(q, prefix+strconv.Itoa(seq+1), HoldDetail, body)); werr != nil {
		return errors.Join(err, fmt.Errorf("recording ask hold notice: %w", werr))
	}
	return err
}

// holdSeq is the number of the hold notice keyed key (0 without one), -1
// once the ask was delivered.
func holdSeq(key, prefix string) int {
	if key == "" {
		return 0
	}
	rest := strings.TrimPrefix(key, prefix)
	if rest == deliveredKey {
		return -1
	}
	n, err := strconv.Atoi(rest)
	if err != nil {
		return 0
	}
	return n
}

// noteDelivered records, on a task ask that was held back, that it
// reached its Session: the hold is over.
func (e *Executor) noteDelivered(ctx context.Context, q ask) error {
	if q.global {
		return nil
	}
	prefix := store.AskHoldKey(q.session, q.value)
	last, err := e.Store.LastKeyedEntry(ctx, q.spec.Task, prefix)
	if err != nil {
		return fmt.Errorf("reading ask hold notices: %w", err)
	}
	if holdSeq(last.Key, prefix) <= 0 {
		return nil
	}
	body := notice.PlainText(fmt.Sprintf("The ask reached Session %s: it is no longer held.", q.session))
	if err := e.Store.RecordKeyedEntry(ctx, e.holdEntry(q, prefix+deliveredKey, DeliveredDetail, body)); err != nil {
		return fmt.Errorf("recording ask delivered notice: %w", err)
	}
	return nil
}

func (e *Executor) holdEntry(q ask, key, detail, body string) store.TranscriptEntry {
	return store.TranscriptEntry{TaskID: q.spec.Task, Source: store.SourceGordon, Kind: store.KindNotice,
		Author: e.Author, Detail: detail, Ref: q.session, Key: key, Body: body}
}
