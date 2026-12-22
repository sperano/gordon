package webapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/store"
)

// PathUploads stores a file to attach to a task (the new-task form's
// screenshots, before the task exists; the task page's files): createTask
// or attachUploads names it by the id it answers.
const PathUploads = Prefix + "uploads"

// FileNameHeader carries an upload's file name, percent-encoded (the
// browser's encodeURIComponent). A cross-site form cannot set it, and a
// cross-origin request that does needs a CORS preflight, which nothing
// answers: no other site can store an upload.
const FileNameHeader = "X-Gordon-File-Name"

// Refusals of the upload route.
const (
	ErrBadFileName = "X-Gordon-File-Name must name the file: 1 to 255 bytes, no control character"
	ErrEmptyUpload = "the upload is empty"
)

const (
	// maxUploadsInFlight bounds the uploads stored at once: each holds
	// its whole content in memory (store.MaxUploadBytes).
	maxUploadsInFlight = 2
	// uploadTimeout bounds one upload's store write; the server's read
	// timeout bounds its body's read.
	uploadTimeout = 60 * time.Second
)

// Uploads stores the files attached in the web app (*store.Store).
type Uploads interface {
	StoreUpload(ctx context.Context, name, contentType, author string, content []byte) (store.Upload, error)
}

// UploadReceipt is the answer of a stored upload.
type UploadReceipt struct {
	// ID is the upload's id, a NewTaskFields.attachments entry.
	ID       string `json:"id"`
	FileName string `json:"fileName"`
	Size     int64  `json:"size"`
}

// upload stores the request's body as an upload named by FileNameHeader,
// of the request's content type, by the owner: 201 with an UploadReceipt.
func (a *API) upload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, ErrMethodNotAllowed)
		return
	}
	if a.cfg.Uploads == nil {
		writeError(w, http.StatusNotFound, ErrNotFound)
		return
	}
	name, ok := uploadName(r.Header.Values(FileNameHeader))
	if !ok {
		writeError(w, http.StatusBadRequest, ErrBadFileName)
		return
	}
	if r.ContentLength > store.MaxUploadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, ErrTooLarge)
		return
	}
	if !acquire(a.uploadSlots) {
		writeError(w, http.StatusServiceUnavailable, ErrBusy)
		return
	}
	defer func() { <-a.uploadSlots }()
	content, ok := readUpload(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), uploadTimeout)
	defer cancel()
	u, err := a.cfg.Uploads.StoreUpload(ctx, name, uploadType(r.Header.Get("Content-Type")), a.cfg.Owner, content)
	if errors.Is(err, store.ErrBadUpload) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		a.cfg.Log.Warn("upload failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, ErrUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(UploadReceipt{ID: strconv.FormatInt(u.ID, 10), FileName: u.FileName, //nolint:errcheck // the client went away
		Size: u.Bytes})
}

// readUpload reads the request's body, at most store.MaxUploadBytes of
// it; false once it answered the request (a body too large or empty) or
// the client went away.
func readUpload(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, store.MaxUploadBytes))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, ErrTooLarge)
		return nil, false
	case err != nil:
		return nil, false // the client went away
	case len(content) == 0:
		writeError(w, http.StatusBadRequest, ErrEmptyUpload)
		return nil, false
	}
	return content, true
}

// uploadName is the file name of exactly one FileNameHeader value,
// percent-decoded, without any directory: valid UTF-8 of 1 to
// store.MaxUploadNameBytes bytes, no control character, neither "." nor
// "..".
func uploadName(values []string) (string, bool) {
	if len(values) != 1 {
		return "", false
	}
	name, err := url.PathUnescape(values[0])
	if err != nil {
		return "", false
	}
	name = strings.TrimSpace(name[strings.LastIndexAny(name, `/\`)+1:])
	switch {
	case name == "", name == ".", name == "..", len(name) > store.MaxUploadNameBytes, !utf8.ValidString(name),
		strings.ContainsFunc(name, unicode.IsControl):
		return "", false
	}
	return name, true
}

// uploadType is an upload's content type: the request's media type with
// its parameters, octetStream when it has none or one that does not
// parse. It is metadata only: the attachment route serves an upload
// inline only for an image type it allows.
func uploadType(header string) string {
	mt, params, err := mime.ParseMediaType(header)
	if err != nil {
		return octetStream
	}
	if t := mime.FormatMediaType(mt, params); t != "" {
		return t
	}
	return octetStream
}
