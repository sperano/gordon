package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

// MaxAttachmentBytes caps the file get_attachment returns: its base64
// lands in the agent's context.
const MaxAttachmentBytes = 4 << 20

// Attachments is list_attachments' answer.
type Attachments struct {
	TaskID      int64        `json:"task_id"`
	Attachments []Attachment `json:"attachments"`
}

// Attachment is one attachment of a task.
type Attachment struct {
	ID      int64     `json:"id"`
	Name    string    `json:"name"`
	Mime    string    `json:"mime"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
}

func (s *Server) listAttachments(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	var a taskArgs
	t, err := s.resolve(ctx, own, raw, &a)
	if err != nil {
		return nil, err
	}
	list, verr := s.vikunjaAttachments(ctx, t)
	if verr != nil {
		return nil, s.vikunjaError("attachments", verr)
	}
	out := Attachments{TaskID: t.ID, Attachments: make([]Attachment, len(list))}
	for i, at := range list {
		out.Attachments[i] = attachment(at)
	}
	return structured(out), nil
}

// vikunjaAttachments are the attachments of t's Vikunja task: none for
// a task without one.
func (s *Server) vikunjaAttachments(ctx context.Context, t scoped) ([]upstream.Attachment, error) {
	if t.Row.VikunjaID == store.NoVikunjaID {
		return nil, nil
	}
	return s.reads.Vikunja.Attachments(ctx, t.Row.VikunjaID)
}

func attachment(a upstream.Attachment) Attachment {
	return Attachment{ID: a.ID, Name: a.Name, Mime: a.Mime, Size: a.Size, Created: a.Created}
}

type attachmentArgs struct {
	taskArgs
	AttachmentID int64 `json:"attachment_id"`
}

func (a attachmentArgs) check() *toolError {
	if err := a.taskArgs.check(); err != nil {
		return err
	}
	if a.AttachmentID <= 0 {
		return &toolError{result: ResultInvalid, msg: "attachment_id must be a positive integer", rpc: true}
	}
	return nil
}

// getAttachment answers the attachment's metadata as text, then its
// content: text when it is UTF-8 text, an image, else an embedded blob.
// The attachment must be listed on the task: an id of another task's
// attachment is not found, whatever Vikunja would serve for it.
func (s *Server) getAttachment(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	var a attachmentArgs
	t, err := s.resolve(ctx, own, raw, &a)
	if err != nil {
		return nil, err
	}
	list, verr := s.vikunjaAttachments(ctx, t)
	if verr != nil {
		return nil, s.vikunjaError("attachments", verr)
	}
	var meta *upstream.Attachment
	for i := range list {
		if list[i].ID == a.AttachmentID {
			meta = &list[i]
		}
	}
	if meta == nil {
		return nil, fail(ResultNotFound, "task %d has no attachment %d", t.ID, a.AttachmentID)
	}
	if meta.Size > MaxAttachmentBytes {
		return nil, fail(ResultInvalid, "attachment %d is %d bytes, over the %d byte limit", meta.ID, meta.Size, MaxAttachmentBytes)
	}
	body, served, verr := s.reads.Vikunja.AttachmentContent(ctx, t.Row.VikunjaID, meta.ID, MaxAttachmentBytes)
	if verr != nil {
		if errors.Is(verr, upstream.ErrTooLarge) {
			return nil, fail(ResultInvalid, "attachment %d is over the %d byte limit", meta.ID, MaxAttachmentBytes)
		}
		return nil, s.vikunjaError("attachment", verr)
	}
	return attachmentResult(t.ID, *meta, mediaType(meta.Mime, served), body), nil
}

// mediaType is the attachment's type without parameters: Vikunja's
// recorded one, else the one it served, else application/octet-stream.
func mediaType(recorded, served string) string {
	for _, v := range []string{recorded, served} {
		if t, _, err := mime.ParseMediaType(v); err == nil && t != "" {
			return t
		}
	}
	return "application/octet-stream"
}

// attachmentResult is get_attachment's tool result.
func attachmentResult(task int64, meta upstream.Attachment, mediaType string, body []byte) any {
	info := attachment(meta)
	info.Mime = mediaType
	var content map[string]any
	switch {
	// Text first: an SVG is an image/ type the agent reads as XML.
	case isText(mediaType) && utf8.Valid(body):
		content = textContent(string(body))
	case strings.HasPrefix(mediaType, "image/"):
		content = map[string]any{"type": "image", "mimeType": mediaType, "data": base64.StdEncoding.EncodeToString(body)}
	default:
		content = map[string]any{"type": "resource", "resource": map[string]any{
			"uri":      fmt.Sprintf("gordon://tasks/%d/attachments/%d", task, meta.ID),
			"mimeType": mediaType, "blob": base64.StdEncoding.EncodeToString(body)}}
	}
	return map[string]any{"content": []any{textContent(marshal(info)), content}}
}

// isText reports whether a media type is text the agent reads as such.
func isText(t string) bool {
	switch {
	case strings.HasPrefix(t, "text/"), strings.HasSuffix(t, "+json"), strings.HasSuffix(t, "+xml"):
		return true
	}
	switch t {
	case "application/json", "application/xml", "application/x-yaml", "application/yaml":
		return true
	}
	return false
}
