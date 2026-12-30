// Package sessionrestart restarts a chat task's Kelos Session at the
// owner's request (the restart-session command): its pod is deleted, and
// the Session's StatefulSet makes it again, with the Session's workspace
// claim (clones, wiki, the runtime's journal) as it was. The next turn
// resumes the conversation as any resumed Session does.
package sessionrestart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
)

// KeyPrefix starts the key of a restart's notice:
// session-restart/<session>/<value>, one per restart (a refusal's ends
// in RefusedKeySuffix).
const KeyPrefix = "session-restart/"

// RefusedKeySuffix ends the key of a restart's refusal notice.
const RefusedKeySuffix = "/refused"

// The details of a restart's notices.
const (
	// DetailRestarted: the Session's pod was deleted (or one started
	// after the request runs already).
	DetailRestarted = "session-restarted"
	// DetailSkipped: the Session had no pod to restart (missing, being
	// deleted, suspended or not started).
	DetailSkipped = "session-restart-skipped"
	// DetailRefused: the API server refused the pod's read or delete.
	DetailRefused = "session-restart-refused"
)

// MaxReason caps, in runes, the API server's refusal a notice quotes.
const MaxReason = 300

// Kelos reads a Session and its pod, and deletes the pod.
type Kelos interface {
	GetSession(ctx context.Context, name string) (kelos.Session, error)
	GetPod(ctx context.Context, name string) (kelos.Pod, error)
	DeletePod(ctx context.Context, name, uid string) error
}

// Store records a restart's notice in the chat task's thread, once per
// key.
type Store interface {
	RecordKeyedEntry(ctx context.Context, e store.TranscriptEntry) error
}

// Executor performs restart-session actions. Each attempt reads the
// Session and its pod afresh: a pod created after the command was
// received is a restart's already (an earlier attempt whose answer was
// lost), so it is never deleted again; any other is deleted, its UID as
// the precondition. It takes no target lock: a restart never waits for
// the turn under way, which it cuts off (a stuck turn is what it is for).
// A Session with no pod is not woken up: the notice says so.
type Executor struct {
	Kelos Kelos
	Store Store
	// Author is the notices' author, Gordon's service user.
	Author string
	Log    *slog.Logger
}

// restart is one restart-session action, parsed.
type restart struct {
	spec    route.RestartSpec
	session string
	key     string
}

// Execute restarts the Session; see Executor.
func (e *Executor) Execute(ctx context.Context, a action.Action) error {
	r, err := parse(a)
	if err != nil {
		return outcome.Permanent(err)
	}
	return e.restart(ctx, r)
}

// Recover reports nothing applied: Execute reads the pod afresh, which
// finds a restart already made.
func (e *Executor) Recover(context.Context, action.Action) (bool, error) { return false, nil }

func parse(a action.Action) (restart, error) {
	var spec route.RestartSpec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil {
		return restart{}, fmt.Errorf("restart %q: bad detail: %w", a.Key, err)
	}
	_, name, ok := strings.Cut(strings.TrimPrefix(string(a.Target), "kelos-session/"), "/")
	if !ok || name == "" || spec.Task <= 0 || a.Value == "" {
		return restart{}, fmt.Errorf("restart %q: no session, task or value", a.Key)
	}
	return restart{spec: spec, session: name, key: KeyPrefix + name + "/" + a.Value}, nil
}

func (e *Executor) restart(ctx context.Context, r restart) error {
	s, err := e.Kelos.GetSession(ctx, r.session)
	switch {
	case kelos.IsNotFound(err):
		return e.record(ctx, r, r.key, DetailSkipped, fmt.Sprintf("Session %s does not exist: nothing to restart.", r.session))
	case err != nil:
		return e.failed(ctx, r, fmt.Errorf("reading session %s: %w", r.session, err))
	case s.Metadata.DeletionTimestamp != "":
		return e.record(ctx, r, r.key, DetailSkipped, fmt.Sprintf("Session %s is being deleted: nothing to restart.", r.session))
	case s.Status.PodName == "":
		return e.record(ctx, r, r.key, DetailSkipped, fmt.Sprintf(
			"Session %s has no pod to restart (phase %s): its next message starts it.", r.session, phase(s)))
	}
	pod := s.Status.PodName
	if err := e.deletePod(ctx, r, pod); err != nil {
		return e.failed(ctx, r, err)
	}
	return e.record(ctx, r, r.key, DetailRestarted, fmt.Sprintf("Session %s restarted: its pod %s was deleted, and "+
		"Kelos starts a new one. Its workspace and this conversation are kept; a turn under way was cut off.",
		r.session, pod))
}

// deletePod deletes pod unless it is gone, going, or started after the
// request (fresh).
func (e *Executor) deletePod(ctx context.Context, r restart, pod string) error {
	p, err := e.Kelos.GetPod(ctx, pod)
	switch {
	case kelos.IsNotFound(err):
		return nil
	case err != nil:
		return fmt.Errorf("reading pod %s: %w", pod, err)
	case p.Metadata.DeletionTimestamp != "" || fresh(p, r.spec.RequestedAt):
		return nil
	}
	if err := e.Kelos.DeletePod(ctx, pod, p.Metadata.UID); err != nil && !kelos.IsConflict(err) {
		return fmt.Errorf("deleting pod %s: %w", pod, err)
	}
	e.log().Info("session pod deleted for a restart", "session", r.session, "pod", pod, "uid", p.Metadata.UID)
	return nil
}

// fresh reports a pod created after the restart was requested: a
// restart's own. A pod created in the same second (the API server's
// timestamps have no fraction) is deleted: a second restart, never a
// restart skipped.
func fresh(p kelos.Pod, requested time.Time) bool {
	if requested.IsZero() {
		return false
	}
	created, err := time.Parse(time.RFC3339, p.Metadata.CreationTimestamp)
	return err == nil && created.After(requested)
}

// failed records a refusal's notice for a refused read or delete (a
// missing right: retrying will not grant it) and gives up; any other
// error is a failed attempt, retried.
func (e *Executor) failed(ctx context.Context, r restart, err error) error {
	if !kelos.IsRefused(err) {
		return err
	}
	body := fmt.Sprintf("Gordon could not restart Session %s (%s): check the worker's rights on the Session's pod.",
		r.session, cut(err.Error()))
	if werr := e.record(ctx, r, r.key+RefusedKeySuffix, DetailRefused, body); werr != nil {
		return errors.Join(err, werr)
	}
	return outcome.Permanent(err)
}

// record records a notice of the restart in the chat task's thread.
func (e *Executor) record(ctx context.Context, r restart, key, detail, body string) error {
	err := e.Store.RecordKeyedEntry(ctx, store.TranscriptEntry{TaskID: r.spec.Task, Source: store.SourceGordon,
		Kind: store.KindNotice, Author: e.Author, Detail: detail, Ref: r.session, Key: key, Body: notice.PlainText(body)})
	if err != nil {
		return fmt.Errorf("recording the restart's notice: %w", err)
	}
	return nil
}

// phase is the Session's phase, "unknown" without one.
func phase(s kelos.Session) string {
	if s.Status.Phase == "" {
		return "unknown"
	}
	return s.Status.Phase
}

// cut caps s at MaxReason runes.
func cut(s string) string {
	if r := []rune(s); len(r) > MaxReason {
		return string(r[:MaxReason]) + "…"
	}
	return s
}

func (e *Executor) log() *slog.Logger {
	if e.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return e.Log
}
