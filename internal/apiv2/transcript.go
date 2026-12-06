package apiv2

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// PathTaskTranscript is a task's transcript route, a ServeMux pattern:
// {id} is the Gordon task id.
const PathTaskTranscript = Prefix + "tasks/{id}/transcript"

const (
	// transcriptTimeout bounds one transcript read's database round trips.
	transcriptTimeout = 5 * time.Second
	// maxTranscriptRequests bounds the transcript reads in flight.
	maxTranscriptRequests = 4
	// DefaultTranscriptLimit and MaxTranscriptLimit are a page's entries
	// without a limit parameter and at most.
	DefaultTranscriptLimit = 200
	MaxTranscriptLimit     = 1000
)

// Transcript refusals, the error of their body.
const (
	ErrTranscriptNotConfigured = "transcript API not configured"
	ErrNoTask                  = "no such task"
	ErrBadTaskID               = "task id must be a positive integer"
	ErrBadAfter                = "after must be a positive entry id"
)

// ErrBadLimit refuses a limit outside 1 to MaxTranscriptLimit.
var ErrBadLimit = fmt.Sprintf("limit must be an integer from 1 to %d", MaxTranscriptLimit)

// TranscriptStore is what the transcript route reads.
type TranscriptStore interface {
	TaskTranscript(ctx context.Context, id, after int64, limit int) (int64, []store.TranscriptRecord, error)
}

// TranscriptConfig enables the transcript route: the store and the file
// holding the bearer token (the settings routes' token).
type TranscriptConfig struct {
	Store     TranscriptStore
	TokenFile string
}

// TranscriptPage is the body of a transcript answer: the task's entries,
// in recording order. Next, when set, is the after of the following page.
type TranscriptPage struct {
	TaskID        int64             `json:"task_id"`
	VikunjaTaskID int64             `json:"vikunja_task_id"`
	Entries       []TranscriptEntry `json:"entries"`
	Next          int64             `json:"next,omitempty"`
}

// TranscriptEntry is one entry of a transcript page. Body is Vikunja's
// HTML for source vikunja, Markdown for github, empty for gordon.
type TranscriptEntry struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Source string    `json:"source"`
	Kind   string    `json:"kind"`
	Author string    `json:"author,omitempty"`
	Detail string    `json:"detail,omitempty"`
	Ref    string    `json:"ref,omitempty"`
	Body   string    `json:"body,omitempty"`
}

// WithTranscript enables the transcript route; without it the route
// answers 503.
func (a *API) WithTranscript(c TranscriptConfig) *API {
	a.transcript = &c
	return a
}

// taskTranscript serves PathTaskTranscript: GET ?after=<entry id>&limit=<n>.
func (a *API) taskTranscript(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeJSON(w, http.StatusMethodNotAllowed, Error{Error: ErrMethodNotAllowed})
		return
	}
	if a.transcript == nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ErrTranscriptNotConfigured})
		return
	}
	if status, msg := authorize(r, a.transcript.TokenFile, ErrTranscriptNotConfigured); status != 0 {
		writeRefusal(w, status, msg)
		return
	}
	id, after, limit, msg := transcriptQuery(r)
	if msg != "" {
		writeJSON(w, http.StatusBadRequest, Error{Error: msg})
		return
	}
	select {
	case a.transcriptSlots <- struct{}{}:
		defer func() { <-a.transcriptSlots }()
	default:
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonBusy})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), transcriptTimeout)
	defer cancel()
	vikunja, entries, err := a.transcript.Store.TaskTranscript(ctx, id, after, limit)
	switch {
	case errors.Is(err, store.ErrNoTask):
		writeJSON(w, http.StatusNotFound, Error{Error: ErrNoTask})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonDatabase})
	default:
		writeJSON(w, http.StatusOK, transcriptPage(id, vikunja, entries, limit))
	}
}

// transcriptQuery reads the task id, after (0 when absent) and limit
// (DefaultTranscriptLimit when absent); msg names the first bad one.
func transcriptQuery(r *http.Request) (id, after int64, limit int, msg string) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, 0, 0, ErrBadTaskID
	}
	q := r.URL.Query()
	if s := q.Get("after"); s != "" {
		if after, err = strconv.ParseInt(s, 10, 64); err != nil || after <= 0 {
			return 0, 0, 0, ErrBadAfter
		}
	}
	limit = DefaultTranscriptLimit
	if s := q.Get("limit"); s != "" {
		if limit, err = strconv.Atoi(s); err != nil || limit < 1 || limit > MaxTranscriptLimit {
			return 0, 0, 0, ErrBadLimit
		}
	}
	return id, after, limit, ""
}

// transcriptPage is the answer of a read of limit entries: a full page
// names its last entry as the next page's after.
func transcriptPage(id, vikunja int64, records []store.TranscriptRecord, limit int) TranscriptPage {
	page := TranscriptPage{TaskID: id, VikunjaTaskID: vikunja, Entries: make([]TranscriptEntry, len(records))}
	for i, e := range records {
		page.Entries[i] = TranscriptEntry{ID: e.ID, At: e.At, Source: string(e.Source), Kind: string(e.Kind),
			Author: e.Author, Detail: e.Detail, Ref: e.Ref, Body: e.Body}
	}
	if len(records) == limit {
		page.Next = records[len(records)-1].ID
	}
	return page
}
