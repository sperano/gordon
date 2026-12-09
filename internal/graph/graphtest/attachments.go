package graphtest

import (
	"context"
	"slices"

	"github.com/sperano/gordon/internal/store"
)

// VikunjaTaskID finds the view of Vikunja task vikunjaID.
func (s *Store) VikunjaTaskID(_ context.Context, vikunjaID int64) (int64, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("VikunjaTaskID"); err != nil {
		return 0, err
	}
	for _, v := range s.Views {
		if v.Row.VikunjaID == vikunjaID {
			return v.ID, nil
		}
	}
	return 0, store.ErrNoTask
}

// TaskAttachments reads Attachments[id].
func (s *Store) TaskAttachments(_ context.Context, id int64) ([]store.StoredAttachment, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("TaskAttachments"); err != nil {
		return nil, err
	}
	return slices.Clone(s.Attachments[id]), nil
}

// AttachmentContent serves a stored attachment's Content in chunks of
// chunk bytes (store.ErrNoAttachment for one without content).
func (s *Store) AttachmentContent(_ context.Context, id int64, start func(store.StoredAttachment) error,
	write func([]byte) error) error {
	s.Lock()
	err := s.read("AttachmentContent")
	var found *store.StoredAttachment
	for _, list := range s.Attachments {
		for i := range list {
			if list[i].ID == id && list[i].Missing == "" {
				found = &list[i]
			}
		}
	}
	data := slices.Clone(s.Content[id])
	s.Unlock()
	if err != nil {
		return err
	}
	if found == nil {
		return store.ErrNoAttachment
	}
	if err := start(*found); err != nil {
		return err
	}
	for len(data) > 0 {
		n := min(len(data), testChunk)
		if err := write(data[:n]); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

// testChunk is the fake's chunk size: small, so a test sees several.
const testChunk = 4

// MissingUploads implements graph.Store: the ids not in Uploads.
func (s *Store) MissingUploads(_ context.Context, ids []int64) ([]int64, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("MissingUploads"); err != nil {
		return nil, err
	}
	var out []int64
	for _, id := range ids {
		if !slices.Contains(s.Uploads, id) {
			out = append(out, id)
		}
	}
	return out, nil
}
