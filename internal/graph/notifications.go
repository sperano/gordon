package graph

import (
	"context"
	"fmt"

	"github.com/sperano/gordon/internal/store"
)

// NotificationLimit is the most unread notifications the notifications
// query lists.
const NotificationLimit = 50

// notifications reads the latest NotificationLimit unread notifications
// and the unread count; an error for a kind the schema lacks.
func (r *Resolver) notifications(ctx context.Context) (*Notifications, error) {
	ns, unread, err := r.Store.Notifications(ctx, NotificationLimit)
	if err != nil {
		return nil, err
	}
	out := &Notifications{Unread: unread, Items: make([]Notification, 0, len(ns))}
	for _, n := range ns {
		kind := NotificationKind(enumName(string(n.Kind)))
		if !kind.IsValid() {
			return nil, fmt.Errorf("notification %d: unknown kind %q", n.ID, n.Kind)
		}
		out.Items = append(out.Items, Notification{ID: ID(n.ID), Task: ID(n.Task), Title: n.Title,
			Project: n.Project, Kind: kind, At: n.At, ReadAt: n.ReadAt})
	}
	return out, nil
}

// markNotificationsRead marks read the unread notifications up to upTo,
// only task's when it is not nil.
func (r *Resolver) markNotificationsRead(ctx context.Context, upTo ID, task *ID) (int, error) {
	var t *int64
	if task != nil {
		id := int64(*task)
		t = &id
	}
	n, err := r.Store.MarkNotificationsRead(ctx, int64(upTo), t)
	return int(n), err
}

// notificationStore is the notifications' part of Store.
type notificationStore interface {
	// Notifications are the latest limit unread notifications, newest
	// first, and the unread count (store.Store.Notifications).
	Notifications(ctx context.Context, limit int) ([]store.Notification, int, error)
	// MarkNotificationsRead marks read the unread ones up to upTo, only
	// task's when not nil, and answers how many.
	MarkNotificationsRead(ctx context.Context, upTo int64, task *int64) (int64, error)
}
