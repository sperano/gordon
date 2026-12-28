package globalsession

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// LimitSession is the deferred_total limit label of a replace waiting
// for the Session it replaces, or its workspace claim, to go (the ask
// lane's label: both wait on a Session).
const LimitSession = "session"

// Kelos reads, creates (or dry-runs the create of) and deletes the
// global Session, and reads its workspace claim.
type Kelos interface {
	GetSession(ctx context.Context, name string) (kelos.Session, error)
	CreateSession(ctx context.Context, obj map[string]any) (kelos.Session, error)
	DryRunCreateSession(ctx context.Context, obj map[string]any) error
	DeleteSession(ctx context.Context, name, uid string) error
	ClaimExists(ctx context.Context, name string) (bool, error)
}

// Store reads the owner's choice, records the running Session and
// serializes the writes to the Session.
type Store interface {
	GlobalSessionState(ctx context.Context) (store.GlobalSession, error)
	RecordGlobalSession(ctx context.Context, template string, revision int64, uid string) error
	WithTargetLock(ctx context.Context, target string, fn func(context.Context) error) error
}

// Errors a replace is deferred with while it waits.
var (
	errTerminating = errors.New("the global session is being deleted")
	errReplacing   = errors.New("the global session was deleted: waiting for it to go")
	errClaim       = errors.New("the global session's workspace claim is still there")
	errTaken       = errors.New("a global session was created meanwhile")
)

// Executor performs replace actions (action.ReplaceGlobalSession). Each
// attempt reads the Session afresh, so a retry after an ambiguous write
// finds where the last one left: a Session created from the action's
// template is recorded and kept; any other is deleted (its UID as the
// precondition), once a server-side dry run of the new Session's create
// is admitted, and the action deferred until it is gone, then until its
// workspace claim is (Kelos makes the new Session's claim under the same
// name, and refuses a claim another Session owns); then the template's
// Session is created and recorded. An action the owner's choice moved
// past since is done without a write: the reconcile pass queues the
// newer one. The writes hold the Session's target lock, which asks to it
// hold too, so a replace never deletes a Session while an ask posts to it.
//
// An admission refusal (Kelos's Session guard not admitting the
// template's spec yet: its configuration syncs apart from Gordon's) is
// a failed attempt, retried with the outbox's backoff until its attempts
// run out: a refused dry run keeps the old Session meanwhile, and a
// refused create (no Session left) is retried rather than given up.
type Executor struct {
	Kelos     Kelos
	Store     Store
	Global    profile.GlobalSession
	BusyDelay time.Duration
	Log       *slog.Logger
}

// Execute replaces the Session; see Executor.
func (e *Executor) Execute(ctx context.Context, a action.Action) error {
	var spec Spec
	if err := json.Unmarshal([]byte(a.Detail), &spec); err != nil || spec.Template == "" {
		return outcome.Permanent(fmt.Errorf("replace %q: bad detail", a.Key))
	}
	if !e.Global.Managed() {
		return outcome.Permanent(errors.New("the global session has no templates"))
	}
	return e.Store.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		return e.replace(ctx, spec)
	})
}

// Recover reports nothing applied: Execute reads the Session afresh,
// which finds a create already made.
func (e *Executor) Recover(context.Context, action.Action) (bool, error) { return false, nil }

func (e *Executor) replace(ctx context.Context, spec Spec) error {
	state, err := e.Store.GlobalSessionState(ctx)
	if err != nil {
		return fmt.Errorf("reading the global session's choice: %w", err)
	}
	want := Desired(e.Global, state)
	if want.Template != spec.Template || want.Hash != spec.Hash {
		e.log().Info("global session replace superseded", "template", spec.Template, "now", want.Template)
		return nil
	}
	s, err := e.Kelos.GetSession(ctx, e.Global.Name)
	switch {
	case kelos.IsNotFound(err):
		return e.create(ctx, want, state.Revision)
	case err != nil:
		return fmt.Errorf("reading session %s: %w", e.Global.Name, err)
	case s.Metadata.DeletionTimestamp != "":
		return e.wait(errTerminating)
	case Matches(s, want):
		return e.Store.RecordGlobalSession(ctx, want.Template, state.Revision, s.Metadata.UID)
	}
	obj, err := e.render(want, state.Revision)
	if err != nil {
		return err
	}
	if err := e.Kelos.DryRunCreateSession(ctx, obj); err != nil && !kelos.IsAlreadyExists(err) {
		return fmt.Errorf("dry-run creating session %s, kept until it is admitted: %w", e.Global.Name, err)
	}
	if err := e.Kelos.DeleteSession(ctx, e.Global.Name, s.Metadata.UID); err != nil && !kelos.IsConflict(err) {
		return fmt.Errorf("deleting session %s: %w", e.Global.Name, err)
	}
	e.log().Info("global session deleted for a replace", "template", want.Template, "uid", s.Metadata.UID)
	return e.wait(errReplacing)
}

// create makes the template's Session once the old one's workspace
// claim is gone, and records it. A refused create is a failed attempt,
// retried (see Executor).
func (e *Executor) create(ctx context.Context, want Spec, revision int64) error {
	claim, err := e.Kelos.ClaimExists(ctx, e.Global.WorkspaceClaim())
	if err != nil {
		return fmt.Errorf("reading claim %s: %w", e.Global.WorkspaceClaim(), err)
	}
	if claim {
		return e.wait(errClaim)
	}
	obj, err := e.render(want, revision)
	if err != nil {
		return err
	}
	s, err := e.Kelos.CreateSession(ctx, obj)
	switch {
	case kelos.IsAlreadyExists(err):
		return e.wait(errTaken)
	case err != nil:
		return fmt.Errorf("creating session %s: %w", e.Global.Name, err)
	}
	e.log().Info("global session created", "template", want.Template, "uid", s.Metadata.UID)
	return e.Store.RecordGlobalSession(ctx, want.Template, revision, s.Metadata.UID)
}

// render is want's Session object at revision; a template missing or
// that cannot render is permanent.
func (e *Executor) render(want Spec, revision int64) (map[string]any, error) {
	t, ok := e.Global.Template(want.Template)
	if !ok {
		return nil, outcome.Permanent(fmt.Errorf("no template %s", want.Template))
	}
	obj, err := Render(e.Global, t, revision)
	if err != nil {
		return nil, outcome.Permanent(err)
	}
	return obj, nil
}

// wait defers the replace by BusyDelay, no attempt counted.
func (e *Executor) wait(err error) error { return outcome.Deferred(err, LimitSession, e.BusyDelay) }

func (e *Executor) log() *slog.Logger {
	if e.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return e.Log
}
