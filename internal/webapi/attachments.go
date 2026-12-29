package webapi

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"slices"
	"strconv"

	"github.com/sperano/gordon/internal/store"
)

// PathAttachment serves an imported attachment's content
// (graph Attachment.url).
const PathAttachment = Prefix + "attachments/{id}"

// Refusals of the attachment route.
const (
	ErrBadAttachmentID = "attachment id must be a positive integer"
	ErrNoAttachment    = "no such attachment"
)

// Headers of an attachment's answer: the content never changes once
// stored, and no browser may run it as a page of this origin.
const (
	attachmentCache = "private, max-age=86400, immutable"
	attachmentCSP   = "default-src 'none'; sandbox"
	octetStream     = "application/octet-stream"
)

// inlineTypes are the content types shown in the page (an image a body
// embeds); every other attachment is a download of octetStream, whatever
// type the import recorded. An SVG can carry script: it is shown under
// svgCSP, which runs none, and the page embeds it as an image, which
// runs none either (an agent's mock, the MCP server's attach_image).
var inlineTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp", svgType}

// svgType is an SVG image's content type.
const svgType = "image/svg+xml"

// svgCSP is attachmentCSP with the SVG's own inline styles allowed: a
// style runs no script, and an SVG drawn with a style element would
// otherwise lose its colors when opened on its own.
const svgCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

// Attachments reads the imported attachments' content (*store.Store).
type Attachments interface {
	AttachmentContent(ctx context.Context, id int64, start func(store.StoredAttachment) error,
		write func(chunk []byte) error) error
}

// attachment streams attachment id's content, chunk by chunk.
func (a *API) attachment(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, ErrMethodNotAllowed)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, ErrBadAttachmentID)
		return
	}
	if a.cfg.Attachments == nil {
		writeError(w, http.StatusNotFound, ErrNoAttachment)
		return
	}
	if !acquire(a.querySlots) {
		writeError(w, http.StatusServiceUnavailable, ErrBusy)
		return
	}
	defer func() { <-a.querySlots }()
	started := false
	err = a.cfg.Attachments.AttachmentContent(r.Context(), id, func(at store.StoredAttachment) error {
		started = true
		attachmentHeaders(w.Header(), at)
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodHead {
			return errHead
		}
		return nil
	}, func(chunk []byte) error {
		_, err := w.Write(chunk)
		return err
	})
	switch {
	case err == nil, errors.Is(err, errHead):
	case errors.Is(err, store.ErrNoAttachment):
		writeError(w, http.StatusNotFound, ErrNoAttachment)
	case !started:
		a.cfg.Log.Warn("attachment read failed", "attachment", id, "error", err)
		writeError(w, http.StatusServiceUnavailable, ErrUnavailable)
	default:
		// Mid-body: the short body (Content-Length) tells the client.
		a.cfg.Log.Warn("attachment stream cut short", "attachment", id, "error", err)
	}
}

// errHead ends a HEAD answer after its headers.
var errHead = errors.New("head")

// attachmentHeaders describe at's content: an allowed image inline, all
// else a download, under its file name.
func attachmentHeaders(h http.Header, at store.StoredAttachment) {
	disposition, ctype, csp := "attachment", octetStream, attachmentCSP
	if mt, _, err := mime.ParseMediaType(at.ContentType); err == nil && slices.Contains(inlineTypes, mt) {
		disposition, ctype = "inline", mt
	}
	if ctype == svgType {
		csp = svgCSP
	}
	if d := mime.FormatMediaType(disposition, map[string]string{"filename": at.FileName}); d != "" {
		disposition = d
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Disposition", disposition)
	h.Set("Content-Length", strconv.FormatInt(at.Bytes, 10))
	h.Set("Content-Security-Policy", csp)
	h.Set("Cache-Control", attachmentCache)
}
