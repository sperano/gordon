package lifecycle

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// NtfySends keeps the ntfy sends of a task's heads (store.Store's
// ntfy_sends): a reservation before each send, then its outcome.
type NtfySends interface {
	NtfySends(ctx context.Context, task int64, sha string) ([]store.NtfySend, error)
	ReserveNtfySend(ctx context.Context, task int64, sha string, attempt int) error
	SetNtfyOutcome(ctx context.Context, task int64, sha string, attempt int, o store.NtfyOutcome) error
}

// DeliveredWriteAttempts bounds the tries at recording a send's outcome
// (its delivery or its failure): the send itself is never repeated for
// it.
const DeliveredWriteAttempts = 3

// errNtfySend is a request to ntfy that got no answer. The transport's
// error is dropped: a url.Error carries the endpoint, whose path is the
// private topic.
var errNtfySend = errors.New("ntfy: request failed")

// MaxUnconfirmedSends bounds the sends whose outcome could not be
// recorded. Legacy (pr_ready_notify.MAX_UNCONFIRMED_ATTEMPTS) allowed 3;
// Gordon allows 1: a reservation without an outcome may be a send that
// succeeded, and a later decision of the head must not send it again.
const MaxUnconfirmedSends = 1

// Ntfy publishes to a private ntfy topic with a bearer token, over HTTPS
// only, never following a redirect (which would carry the token away).
type Ntfy struct {
	URL, Topic, Token string
	HTTP              *http.Client
}

// ErrNtfyConfig is an ntfy publisher missing a setting or not on HTTPS.
var ErrNtfyConfig = errors.New("ntfy configuration")

// valid is pr_ready_notify.validate_config.
func (n *Ntfy) valid() error {
	if n == nil || n.URL == "" || n.Topic == "" || n.Token == "" || n.HTTP == nil {
		return fmt.Errorf("%w: missing URL, topic or token", ErrNtfyConfig)
	}
	if u, err := url.Parse(n.URL); err != nil || u.Scheme != "https" {
		return fmt.Errorf("%w: the URL must use HTTPS", ErrNtfyConfig)
	}
	return nil
}

// Publish is pr_ready_notify.publish: the PR, its full head SHA and URL.
// The answer's body is never read.
func (n *Ntfy) Publish(ctx context.Context, h notice.Head) error {
	if err := n.valid(); err != nil {
		return err
	}
	endpoint := strings.TrimRight(n.URL, "/") + "/" + url.PathEscape(n.Topic)
	ref := fmt.Sprintf("%s#%d", h.Repo, h.Number)
	body := fmt.Sprintf("PR ready: %s\nHead: %s\n%s", ref, h.SHA, h.URL())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader([]byte(body)))
	if err != nil {
		return outcome.Permanent(err)
	}
	req.Header.Set("Authorization", "Bearer "+n.Token)
	req.Header.Set("Title", "PR ready: "+ref)
	req.Header.Set("Click", h.URL())
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	client := *n.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return errNtfySend
	}
	resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("ntfy: HTTP %d", resp.StatusCode)
	}
	return nil
}

// sendState is a head's ntfy bookkeeping.
type sendState struct {
	delivered bool
	// unconfirmed are the sends whose outcome is unknown.
	unconfirmed int
	next        int
}

func (e *Executor) sendState(ctx context.Context, task int64, sha string) (sendState, error) {
	sends, err := e.Sends.NtfySends(ctx, task, sha)
	if err != nil {
		return sendState{}, err
	}
	s := sendState{next: 1}
	for _, n := range sends {
		s.delivered = s.delivered || n.Outcome == store.NtfyDelivered
		if n.Outcome == store.NtfyPending {
			s.unconfirmed++
		}
		s.next = max(s.next, n.Attempt+1)
	}
	return s, nil
}

func notifyHead(a action.Action) (notice.Head, error) {
	h, err := notice.ParseHead(a.Detail)
	if err != nil || h.SHA != a.Value {
		return notice.Head{}, outcome.Permanent(fmt.Errorf("notify head %q for %q", a.Detail, a.Value))
	}
	return h, nil
}

// notifyApplied reports nothing left to send: the head delivered, or
// MaxUnconfirmedSends sends whose outcome is unknown (pr_ready_notify.run
// stops there rather than notify the owner again and again).
func (e *Executor) notifyApplied(ctx context.Context, a action.Action) (bool, error) {
	id, err := taskTarget(a)
	if err != nil {
		return false, err
	}
	if _, err := notifyHead(a); err != nil {
		return false, err
	}
	s, err := e.sendState(ctx, id, a.Value)
	return s.delivered || s.unconfirmed >= MaxUnconfirmedSends, err
}

// notify is pr_ready_notify.send_attempt, under the task's target lock
// so two decisions of one head never send it twice: the reservation is
// recorded first (a send is never made without it), then the send, then
// the delivery, or the reservation's failure for a later retry. A send
// whose delivery cannot be recorded fails permanently: a retry would
// send it again.
func (e *Executor) notify(ctx context.Context, a action.Action) error {
	id, _ := taskTarget(a)
	h, err := notifyHead(a)
	if err != nil {
		return err
	}
	if err := e.Ntfy.valid(); err != nil {
		return outcome.Permanent(err)
	}
	ctx, cancel := context.WithTimeout(ctx, noticeLockTimeout)
	defer cancel()
	return e.Lock.WithTargetLock(ctx, string(a.Target), func(ctx context.Context) error {
		s, err := e.sendState(ctx, id, h.SHA)
		if err != nil || s.delivered || s.unconfirmed >= MaxUnconfirmedSends {
			return err
		}
		if err := e.Sends.ReserveNtfySend(ctx, id, h.SHA, s.next); err != nil {
			return err
		}
		if err := e.Ntfy.Publish(ctx, h); err != nil {
			if rerr := e.recordOutcome(ctx, id, h.SHA, s.next, store.NtfyFailed); rerr != nil {
				return errors.Join(err, outcome.Permanent(fmt.Errorf("ntfy failed, failure not recorded: %w", rerr)))
			}
			return err
		}
		if err := e.recordOutcome(ctx, id, h.SHA, s.next, store.NtfyDelivered); err != nil {
			return outcome.Permanent(fmt.Errorf("ntfy sent, delivery not recorded: %w", err))
		}
		return nil
	})
}

// recordOutcome records a send's outcome, up to DeliveredWriteAttempts
// times. Left unrecorded, the reservation stops every later send of the
// head (MaxUnconfirmedSends).
func (e *Executor) recordOutcome(ctx context.Context, id int64, sha string, attempt int, o store.NtfyOutcome) error {
	var err error
	for range DeliveredWriteAttempts {
		if err = e.Sends.SetNtfyOutcome(ctx, id, sha, attempt, o); err == nil {
			return nil
		}
	}
	return err
}
