package graph

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/webpush"
)

// The web push subscriptions' refusals, the caller's own mistakes.
var (
	ErrWebPushOff = errors.New("web push is off: the deployment sets no VAPID public key")
	// ErrBadSubscription is webpush.ErrSubscription, which the reason
	// webpush.Subscription.Validate gives wraps: the caller sees that
	// reason alone ("invalid push subscription: ...").
	ErrBadSubscription      = webpush.ErrSubscription
	ErrTooManySubscriptions = fmt.Errorf("at most %d browsers may subscribe at once", store.MaxPushSubscriptions)
)

// webPushStore is the push subscriptions' part of Store.
type webPushStore interface {
	// SavePushSubscription stores a subscription or renews its keys
	// (store.ErrTooManyPushSubscriptions past the most).
	SavePushSubscription(ctx context.Context, endpoint, p256dh, auth string) error
	// DeletePushSubscription forgets one, reporting whether it was stored.
	DeletePushSubscription(ctx context.Context, endpoint string) (bool, error)
}

// webPushKey is the deployment's VAPID public key, nil while unset.
func (r *Resolver) webPushKey() *string {
	if r.WebPushKey == "" {
		return nil
	}
	key := r.WebPushKey
	return &key
}

// subscribeWebPush stores a browser's subscription once it validates.
func (r *Resolver) subscribeWebPush(ctx context.Context, endpoint, p256dh, auth string) (bool, error) {
	if r.WebPushKey == "" {
		return false, ErrWebPushOff
	}
	sub := webpush.Subscription{Endpoint: endpoint, P256dh: p256dh, Auth: auth}
	if err := sub.Validate(); err != nil {
		return false, err
	}
	err := r.Store.SavePushSubscription(ctx, endpoint, p256dh, auth)
	if errors.Is(err, store.ErrTooManyPushSubscriptions) {
		return false, ErrTooManySubscriptions
	}
	return err == nil, err
}

// unsubscribeWebPush forgets a browser's subscription; it works with web
// push off too, so a browser can always leave.
func (r *Resolver) unsubscribeWebPush(ctx context.Context, endpoint string) (bool, error) {
	return r.Store.DeletePushSubscription(ctx, endpoint)
}
