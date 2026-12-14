package globalsession

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// PassStore is what the reconcile pass reads and writes.
type PassStore interface {
	GlobalSessionState(ctx context.Context) (store.GlobalSession, error)
	RecordGlobalSession(ctx context.Context, template string, revision int64, uid string) error
	GlobalSessionActionOpen(ctx context.Context) (bool, error)
	QueueGlobalSessionAction(ctx context.Context, a action.Action) error
}

// SessionReader reads the global Session.
type SessionReader interface {
	GetSession(ctx context.Context, name string) (kelos.Session, error)
}

// Pass is the reconciler's global Session pass, which runs when the
// worker starts and then each reconcile interval: while no replace is
// open, it reads the owner's choice and the live Session; a Session
// created from the chosen template as it is now is recorded as running,
// anything else (no Session, one terminating, another template's or
// one the configuration changed since) queues a replace. Without
// templates it does nothing: the Session is deployed with Kelos.
type Pass struct {
	Store     PassStore
	Kelos     SessionReader
	Global    *profile.GlobalSession
	Namespace string
	Log       *slog.Logger
}

// Once compares the Session with the choice once.
func (p *Pass) Once(ctx context.Context) error {
	if p.Global == nil || !p.Global.Managed() {
		return nil
	}
	open, err := p.Store.GlobalSessionActionOpen(ctx)
	if err != nil || open {
		return err
	}
	state, err := p.Store.GlobalSessionState(ctx)
	if err != nil {
		return fmt.Errorf("reading the global session's choice: %w", err)
	}
	want := Desired(*p.Global, state)
	s, err := p.Kelos.GetSession(ctx, p.Global.Name)
	if err != nil && !kelos.IsNotFound(err) {
		return fmt.Errorf("reading session %s: %w", p.Global.Name, err)
	}
	if err == nil && s.Metadata.DeletionTimestamp == "" && Matches(s, want) {
		return p.Store.RecordGlobalSession(ctx, want.Template, state.Revision, s.Metadata.UID)
	}
	a := Action(p.Namespace, *p.Global, want, state.RunningUID)
	if err := p.Store.QueueGlobalSessionAction(ctx, a); err != nil {
		return err
	}
	p.log().Info("global session replace queued", "template", want.Template, "revision", want.Revision,
		"key", a.Key)
	return nil
}

func (p *Pass) log() *slog.Logger {
	if p.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return p.Log
}
