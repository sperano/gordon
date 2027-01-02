package graphtest

import (
	"cmp"
	"context"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// EntryTask implements graph.Store.
func (s *Store) EntryTask(_ context.Context, id int64) (int64, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("EntryTask"); err != nil {
		return 0, err
	}
	for task, entries := range s.Entries {
		v, ok := s.view(task)
		if ok && slices.ContainsFunc(entries, func(e store.TranscriptRecord) bool { return e.ID == id }) {
			return v.ID, nil
		}
	}
	return 0, store.ErrNoEntry
}

// EntriesByKey implements graph.Store.
func (s *Store) EntriesByKey(_ context.Context, keys []string) ([]store.TranscriptRecord, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("EntriesByKey"); err != nil {
		return nil, err
	}
	out := []store.TranscriptRecord{}
	for _, entries := range s.Entries {
		for _, e := range entries {
			if e.Key != "" && slices.Contains(keys, e.Key) {
				out = append(out, e)
			}
		}
	}
	slices.SortFunc(out, func(a, b store.TranscriptRecord) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

// CommandStatus implements graph.Store.
func (s *Store) CommandStatus(_ context.Context, deliveryKey string) (store.CommandStatus, bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("CommandStatus"); err != nil {
		return store.CommandStatus{}, false, err
	}
	st, ok := s.Statuses[deliveryKey]
	return st, ok, nil
}

// GordonTaskByCreateKey implements graph.Store.
func (s *Store) GordonTaskByCreateKey(_ context.Context, createKey string) (int64, bool, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("GordonTaskByCreateKey"); err != nil {
		return 0, false, err
	}
	id, ok := s.Created[createKey]
	return id, ok, nil
}
