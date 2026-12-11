package graphtest

import (
	"context"
	"fmt"
	"slices"
	"time"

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

// TaskIDByKey is the Gordon id of the view keyed key.
func (s *Store) TaskIDByKey(_ context.Context, key int64) (int64, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("TaskIDByKey"); err != nil {
		return 0, err
	}
	for _, v := range s.Views {
		if keyed(v).Row.Key == key {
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

// UploadAttachmentID is the attachment id CopyUploadsUnarchived gives upload id's
// copy, and UploadAt its creation time.
func UploadAttachmentID(id int64) int64 { return 900 + id }

// UploadAt is when CopyUploadsUnarchived copies an upload.
var UploadAt = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

// CopyUploadsUnarchived implements graph.Store as
// store.CopyUploadsUnarchived does: each of uploads joins
// Attachments[task] as upload-<id>.png once, all or none; an unknown or
// archived task, an unknown upload or one copied into another task is
// refused.
func (s *Store) CopyUploadsUnarchived(_ context.Context, task int64, uploads []int64) ([]store.StoredAttachment, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("CopyUploadsUnarchived"); err != nil {
		return nil, err
	}
	v, ok := s.view(task)
	switch {
	case !ok:
		return nil, fmt.Errorf("task %d: %w", task, store.ErrUploadTask)
	case v.Archived:
		return nil, fmt.Errorf("task %d: %w", task, store.ErrUploadArchived)
	}
	for _, id := range uploads {
		if other, ok := s.Copied[id]; !slices.Contains(s.Uploads, id) {
			return nil, fmt.Errorf("upload %d: %w", id, store.ErrNoUpload)
		} else if ok && other != task {
			return nil, fmt.Errorf("upload %d: %w %d", id, store.ErrUploadElsewhere, other)
		}
	}
	if s.Copied == nil {
		s.Copied = map[int64]int64{}
	}
	if s.Attachments == nil {
		s.Attachments = map[int64][]store.StoredAttachment{}
	}
	out := make([]store.StoredAttachment, len(uploads))
	for i, id := range uploads {
		a := store.StoredAttachment{ID: UploadAttachmentID(id), FileName: fmt.Sprintf("upload-%d.png", id),
			ContentType: "image/png", Size: 3, CreatedAt: UploadAt, Author: "owner", Bytes: 3}
		if _, ok := s.Copied[id]; !ok {
			s.Copied[id] = task
			s.Attachments[task] = append(s.Attachments[task], a)
		}
		out[i] = a
	}
	return out, nil
}
