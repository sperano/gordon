package graphtest

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// SavePushSubscription implements graph.Store as
// store.Store.SavePushSubscription does: an endpoint stored already
// gets the new keys, a new one is refused past
// store.MaxPushSubscriptions.
func (s *Store) SavePushSubscription(_ context.Context, endpoint, p256dh, auth string) error {
	s.Lock()
	defer s.Unlock()
	if err := s.read("SavePushSubscription"); err != nil {
		return err
	}
	for i, p := range s.PushSubs {
		if p.Endpoint == endpoint {
			s.PushSubs[i].P256dh, s.PushSubs[i].Auth = p256dh, auth
			return nil
		}
	}
	if len(s.PushSubs) >= store.MaxPushSubscriptions {
		return store.ErrTooManyPushSubscriptions
	}
	s.PushSubs = append(s.PushSubs, store.PushSubscription{ID: int64(len(s.PushSubs) + 1), Endpoint: endpoint,
		P256dh: p256dh, Auth: auth})
	return nil
}

// DeletePushSubscription implements graph.Store as
// store.Store.DeletePushSubscription does.
func (s *Store) DeletePushSubscription(_ context.Context, endpoint string) (bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("DeletePushSubscription"); err != nil {
		return false, err
	}
	n := len(s.PushSubs)
	s.PushSubs = slices.DeleteFunc(s.PushSubs, func(p store.PushSubscription) bool { return p.Endpoint == endpoint })
	return len(s.PushSubs) < n, nil
}
