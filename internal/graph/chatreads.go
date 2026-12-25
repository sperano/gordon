package graph

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/store"
)

// UnreadChatLimit is the most chats the inbox's unreadChats lists: the
// global chat and one per project, with room to spare.
const UnreadChatLimit = 50

// ErrNotChat refuses markChatRead on a task that is no chat task.
var ErrNotChat = errors.New("the task is no chat")

// chatReadStore is the chats' read marks' part of Store.
type chatReadStore interface {
	// UnreadChats are the chats with replies the owner has not read, at
	// most limit (store.Store.UnreadChats).
	UnreadChats(ctx context.Context, limit int) ([]store.UnreadChat, error)
	// MarkChatRead moves a chat's read mark forward to an entry, and
	// reports whether it moved (store.Store.MarkChatRead).
	MarkChatRead(ctx context.Context, task, upTo int64) (bool, error)
}

// unreadChats reads the chats with unread replies, the most recent
// reply first; an error for a listed task whose origin is no chat.
func (r *Resolver) unreadChats(ctx context.Context) ([]UnreadChat, error) {
	chats, err := r.Store.UnreadChats(ctx, UnreadChatLimit)
	if err != nil {
		return nil, err
	}
	out := make([]UnreadChat, 0, len(chats))
	for _, c := range chats {
		u := UnreadChat{Task: ID(c.Task), Title: c.Title, Unread: c.Unread, LastReplyAt: c.LastReplyAt}
		switch c.Origin {
		case store.OriginGlobalChat:
			u.Kind = TaskKindGlobalChat
		case store.OriginProjectChat:
			u.Kind, u.Project = TaskKindProjectChat, &c.Project
		default:
			return nil, fmt.Errorf("unread chat %d: origin %q is no chat", c.Task, c.Origin)
		}
		out = append(out, u)
	}
	return out, nil
}

// markChatRead marks task's replies read up to entry upTo: ErrNotChat
// for a task that is no chat.
func (r *Resolver) markChatRead(ctx context.Context, task, upTo ID) (bool, error) {
	moved, err := r.Store.MarkChatRead(ctx, int64(task), int64(upTo))
	if errors.Is(err, store.ErrNotChat) {
		return false, ErrNotChat
	}
	return moved, err
}
