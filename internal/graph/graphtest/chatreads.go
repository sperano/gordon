package graphtest

import (
	"context"

	"github.com/sperano/gordon/internal/store"
)

// UnreadChats implements graph.Store as store.Store.UnreadChats does:
// UnreadChatList's first limit chats.
func (s *Store) UnreadChats(_ context.Context, limit int) ([]store.UnreadChat, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("UnreadChats"); err != nil {
		return nil, err
	}
	return s.UnreadChatList[:min(limit, len(s.UnreadChatList))], nil
}

// MarkChatRead implements graph.Store as store.Store.MarkChatRead does,
// but for the bound at the chat's last entry: store.ErrNotChat unless
// task is one of Views with a chat origin, and a mark that never moves
// back.
func (s *Store) MarkChatRead(_ context.Context, task, upTo int64) (bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("MarkChatRead"); err != nil {
		return false, err
	}
	if !s.isChat(task) {
		return false, store.ErrNotChat
	}
	if mark, ok := s.ChatReads[task]; ok && mark >= upTo {
		return false, nil
	}
	if s.ChatReads == nil {
		s.ChatReads = map[int64]int64{}
	}
	s.ChatReads[task] = upTo
	return true, nil
}

// isChat reports whether task is one of Views with a chat origin.
func (s *Store) isChat(task int64) bool {
	for _, v := range s.Views {
		if v.ID == task {
			return v.Row.Origin.Chat()
		}
	}
	return false
}
