package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/store"
)

// MaxAttachmentBytes caps the file get_attachment returns: its base64
// lands in the agent's context.
const MaxAttachmentBytes = 4 << 20

// Attachments is list_attachments' answer.
type Attachments struct {
	TaskID      int64        `json:"task_id"`
	Attachments []Attachment `json:"attachments"`
}

// Attachment is one attachment of a task, as Gordon holds it: id is
// Gordon's (get_attachment's attachment_id), vikunja_id the Vikunja
// attachment it was imported from, if any (the id in an older
// description's link). Missing says why its content is not stored.
type Attachment struct {
	ID        int64     `json:"id"`
	VikunjaID int64     `json:"vikunja_id,omitempty"`
	Name      string    `json:"name"`
	Mime      string    `json:"mime"`
	Size      int64     `json:"size"`
	Created   time.Time `json:"created"`
	Missing   string    `json:"missing,omitempty"`
}

func (s *Server) listAttachments(ctx context.Context, who Principal, raw json.RawMessage) (any, *toolError) {
	var a taskArgs
	t, err := s.resolve(ctx, who, raw, &a)
	if err != nil {
		return nil, err
	}
	list, serr := s.reads.Store.TaskAttachments(ctx, t.ID)
	if serr != nil {
		return nil, s.unavailable("attachments", serr)
	}
	out := Attachments{TaskID: t.ID, Attachments: make([]Attachment, len(list))}
	for i, at := range list {
		out.Attachments[i] = attachment(at)
	}
	return structured(out), nil
}

func attachment(a store.StoredAttachment) Attachment {
	return Attachment{ID: a.ID, VikunjaID: a.VikunjaID, Name: a.FileName, Mime: a.ContentType, Size: a.Size,
		Created: a.CreatedAt, Missing: a.Missing}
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

// errOverCap stops reading an attachment whose stored content is longer
// than MaxAttachmentBytes.
var errOverCap = errors.New("attachment over the cap")

// getAttachment answers the attachment's metadata as text, then its
// content: text when it is UTF-8 text, an image, else an embedded blob.
// The attachment must be listed on the task: an id of another task's
// attachment is not found, as is one whose content Gordon does not hold.
func (s *Server) getAttachment(ctx context.Context, who Principal, raw json.RawMessage) (any, *toolError) {
	var a attachmentArgs
	t, err := s.resolve(ctx, who, raw, &a)
	if err != nil {
		return nil, err
	}
	list, serr := s.reads.Store.TaskAttachments(ctx, t.ID)
	if serr != nil {
		return nil, s.unavailable("attachments", serr)
	}
	i := slices.IndexFunc(list, func(at store.StoredAttachment) bool { return at.ID == a.AttachmentID })
	switch {
	case i < 0:
		return nil, fail(ResultNotFound, "task %d has no attachment %d", t.ID, a.AttachmentID)
	case list[i].Missing != "":
		return nil, fail(ResultNotFound, "attachment %d has no stored content: %s", a.AttachmentID, list[i].Missing)
	case list[i].Bytes > MaxAttachmentBytes:
		return nil, fail(ResultInvalid, "attachment %d is %d bytes, over the %d byte limit", a.AttachmentID,
			list[i].Bytes, MaxAttachmentBytes)
	}
	body, serr := s.attachmentBody(ctx, a.AttachmentID)
	switch {
	case errors.Is(serr, errOverCap):
		return nil, fail(ResultInvalid, "attachment %d is over the %d byte limit", a.AttachmentID, MaxAttachmentBytes)
	case errors.Is(serr, store.ErrNoAttachment):
		return nil, fail(ResultNotFound, "task %d has no attachment %d", t.ID, a.AttachmentID)
	case serr != nil:
		return nil, s.unavailable("attachment", serr)
	}
	return attachmentResult(t.ID, list[i], mediaType(list[i].ContentType), body), nil
}

// attachmentBody reads attachment id's stored content, up to
// MaxAttachmentBytes (errOverCap past it).
func (s *Server) attachmentBody(ctx context.Context, id int64) ([]byte, error) {
	var body []byte
	err := s.reads.Store.AttachmentContent(ctx, id, func(store.StoredAttachment) error { return nil },
		func(chunk []byte) error {
			if len(body)+len(chunk) > MaxAttachmentBytes {
				return errOverCap
			}
			body = append(body, chunk...)
			return nil
		})
	return body, err
}

// mediaType is the attachment's recorded type without parameters, else
// application/octet-stream.
func mediaType(recorded string) string {
	if t, _, err := mime.ParseMediaType(recorded); err == nil && t != "" {
		return t
	}
	return "application/octet-stream"
}

// attachmentResult is get_attachment's tool result.
func attachmentResult(task int64, meta store.StoredAttachment, mediaType string, body []byte) any {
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
