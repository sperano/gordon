package asklane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sperano/gordon/internal/globalsession"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// RefreshTimeout bounds a template's refresh command: past it the turn
// goes ahead without it.
const RefreshTimeout = 20 * time.Second

// RefreshFailedDetail is the detail of the notice that a turn went
// ahead without its clones' refresh.
const RefreshFailedDetail = "ask-refresh-failed"

// refreshKey starts the key of an ask's refresh notice: one per ask.
const refreshKey = "ask-refresh/"

// errReplacing holds a chat while the global Session is replaced.
var errReplacing = errors.New("global session being replaced")

// GlobalLifecycle is the global Session's lifecycle when Gordon owns it
// (its templates): a chat waits while the Session is replaced, its reply
// is authored by the running template's variant, and the template's
// refresh command runs in the Session's pod before each turn.
type GlobalLifecycle struct {
	Config profile.GlobalSession
	Store  GlobalStore
	// Refresh runs command in the Session pod pod (nil: none runs).
	Refresh func(ctx context.Context, pod string, command []string) error
}

// GlobalStore reads the owner's choice of template and whether a
// replace is under way.
type GlobalStore interface {
	GlobalSessionState(ctx context.Context) (store.GlobalSession, error)
	GlobalSessionActionOpen(ctx context.Context) (bool, error)
	LastGlobalSessionFailure(ctx context.Context) (store.GlobalSessionFailure, bool, error)
}

// managed reports a chat to a Session Gordon owns.
func (e *Executor) managed(q ask) bool {
	return q.global && e.Global != nil && e.Global.Config.Managed()
}

// replacing holds a chat while its Session is replaced: a replace
// queued or under way, or a choice of template no Session runs yet. A
// replace to the chosen template that failed for good is named in the
// hold (replaceHold): it is not retried until the choice or the template
// changes.
func (e *Executor) replacing(ctx context.Context, q ask) error {
	if !e.managed(q) {
		return nil
	}
	open, err := e.Global.Store.GlobalSessionActionOpen(ctx)
	if err != nil {
		return fmt.Errorf("reading the global session's replace: %w", err)
	}
	state, err := e.Global.Store.GlobalSessionState(ctx)
	if err != nil {
		return fmt.Errorf("reading the global session's choice: %w", err)
	}
	if !open && !globalsession.Switching(e.Global.Config, state) {
		return nil
	}
	return e.replaceHold(ctx, q, state, open)
}

// absent creates an on-demand Session that is missing (err from ready),
// and holds a chat whose Session Gordon owns but which is missing as
// being replaced: the Session recorded as running may be gone (a replace
// deleted it, then failed to create the next one) while the reconcile
// pass has not queued its replace yet. Any other err is returned as it
// is.
func (e *Executor) absent(ctx context.Context, q ask, err error) error {
	if e.onDemand(q) && errors.Is(err, errNoSession) {
		return e.create(ctx, q)
	}
	if !e.managed(q) || !errors.Is(err, errNoSession) {
		return err
	}
	state, serr := e.Global.Store.GlobalSessionState(ctx)
	if serr != nil {
		return fmt.Errorf("reading the global session's choice: %w", serr)
	}
	return e.replaceHold(ctx, q, state, false)
}

// replaceHold holds a chat while the Session is replaced for the choice
// in state; with no replace open, a replace to that choice that failed
// for good is named instead.
func (e *Executor) replaceHold(ctx context.Context, q ask, state store.GlobalSession, open bool) error {
	want := globalsession.Desired(e.Global.Config, state)
	hold := outcome.Deferred(errReplacing, LimitSession, e.BusyDelay)
	if !open {
		reason, failed, err := e.replaceFailure(ctx, want)
		if err != nil {
			return err
		}
		if failed {
			return held(hold, "Gordon could not replace Session %s with template %s, chosen in Settings (%s): "+
				"choose another template, or fix this one in the routing configuration.", q.session, want.Template,
				cut(reason))
		}
	}
	return held(hold, "Session %s is being replaced with template %s, chosen in Settings.", q.session,
		want.Template)
}

// replaceFailure is the error of the newest replace when it failed for
// good making want's template as it is now.
func (e *Executor) replaceFailure(ctx context.Context, want globalsession.Spec) (string, bool, error) {
	f, failed, err := e.Global.Store.LastGlobalSessionFailure(ctx)
	if err != nil {
		return "", false, fmt.Errorf("reading the global session's last replace: %w", err)
	}
	var spec globalsession.Spec
	if !failed || json.Unmarshal([]byte(f.Detail), &spec) != nil || spec.Template != want.Template ||
		spec.Hash != want.Hash {
		return "", false, nil
	}
	return f.LastError, true, nil
}

// stillCurrent, under the Session's target lock (which a replace takes
// for its writes), checks again that no replace is due and that the
// Session is still s, the one read before the lock: a replace queued or
// made meanwhile holds the chat instead of posting to a Session being
// deleted, or with the old one's template.
func (e *Executor) stillCurrent(ctx context.Context, q ask, s kelos.Session) error {
	if !e.managed(q) {
		return nil
	}
	if err := e.replacing(ctx, q); err != nil {
		return err
	}
	cur, err := e.Kelos.GetSession(ctx, q.session)
	if err != nil && !kelos.IsNotFound(err) {
		return fmt.Errorf("reading session %s again: %w", q.session, err)
	}
	if err != nil || cur.Metadata.UID != s.Metadata.UID || cur.Metadata.DeletionTimestamp != "" {
		return held(outcome.Deferred(errReplacing, LimitSession, e.BusyDelay),
			"Session %s was replaced while this ask waited for it.", q.session)
	}
	return nil
}

// fromTemplate gives a chat the variant and refresh command of the
// template its Session s was created from, when Gordon created it.
func (e *Executor) fromTemplate(q ask, s kelos.Session) ask {
	if !e.managed(q) {
		return q
	}
	if t, ok := globalsession.RunningTemplate(e.Global.Config, s); ok {
		q.spec.Variant, q.refresh = t.Variant, t.RefreshCommand
	}
	return q
}

// refresh runs the chat's refresh command in pod, bounded by
// RefreshTimeout within waitCtx; a failure lets the turn go ahead and
// records, once per ask, a notice saying so (ctx bounds the write).
func (e *Executor) refresh(ctx, waitCtx context.Context, q ask, pod string) error {
	if len(q.refresh) == 0 || e.Global == nil || e.Global.Refresh == nil {
		return nil
	}
	rctx, cancel := context.WithTimeout(waitCtx, RefreshTimeout)
	defer cancel()
	err := e.Global.Refresh(rctx, pod, q.refresh)
	if err == nil {
		return nil
	}
	body := notice.PlainText(fmt.Sprintf("Gordon could not refresh Session %s's clones before this turn (%s): "+
		"the turn went ahead with them as they were.", q.session, cut(err.Error())))
	if werr := e.Store.RecordKeyedEntry(ctx, e.holdEntry(q, refreshKey+q.session+"/"+q.value, RefreshFailedDetail,
		body)); werr != nil {
		return fmt.Errorf("recording the refresh notice: %w", werr)
	}
	return nil
}

// cut caps s at MaxSessionMessage runes.
func cut(s string) string {
	if r := []rune(s); len(r) > MaxSessionMessage {
		return string(r[:MaxSessionMessage]) + "…"
	}
	return s
}
