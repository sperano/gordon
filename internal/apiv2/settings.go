package apiv2

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/settings"
	"github.com/sperano/gordon/internal/store"
)

// PathProjectSettings is the settings route of one project, a ServeMux
// pattern: GET reads them, PUT replaces them.
const PathProjectSettings = Prefix + "projects/{name}/settings"

const (
	// settingsTimeout bounds one settings request's database round trip.
	settingsTimeout = 5 * time.Second
	// maxSettingsRequests bounds the settings requests in flight.
	maxSettingsRequests = 4
	// maxSettingsBody caps a PUT body.
	maxSettingsBody = 64 << 10
	bearerPrefix    = "Bearer "
)

// Settings refusals, the error of their body.
const (
	ErrNotConfigured    = "settings API not configured"
	ErrUnauthorized     = "unauthorized"
	ErrNoProject        = "project has no settings"
	ErrBodyTooLarge     = "body too large"
	ErrMethodNotAllowed = "method not allowed"
)

// SettingsStore is what the settings routes read and write.
type SettingsStore interface {
	ProjectSettings(ctx context.Context, project string) (store.ProjectSettings, error)
	UpdateProjectSettings(ctx context.Context, p store.ProjectSettings) (store.ProjectSettings, error)
}

// SettingsConfig enables the settings routes: the store, the routing
// configuration edits are checked against and the file holding the
// bearer token every request must present (re-read on each, so it
// rotates).
type SettingsConfig struct {
	Store     SettingsStore
	Routing   profile.Config
	TokenFile string
}

// ProjectSettings is the body of a settings answer. An empty
// DefaultEffort is the agent's own default; ConcurrencySlots 0 is
// unbounded.
type ProjectSettings struct {
	Project          string    `json:"project"`
	DefaultAgent     string    `json:"default_agent"`
	DefaultMode      string    `json:"default_mode"`
	DefaultEffort    string    `json:"default_effort"`
	Reviewers        []string  `json:"reviewers"`
	ConcurrencySlots int       `json:"concurrency_slots"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// settingsEdit is a PUT body: every field is required.
type settingsEdit struct {
	DefaultAgent     *string   `json:"default_agent"`
	DefaultMode      *string   `json:"default_mode"`
	DefaultEffort    *string   `json:"default_effort"`
	Reviewers        *[]string `json:"reviewers"`
	ConcurrencySlots *int      `json:"concurrency_slots"`
}

// projectSettings serves PathProjectSettings.
func (a *API) projectSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPut {
		w.Header().Set("Allow", "GET, HEAD, PUT")
		writeJSON(w, http.StatusMethodNotAllowed, Error{Error: ErrMethodNotAllowed})
		return
	}
	if a.settings == nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ErrNotConfigured})
		return
	}
	// Authorize first, so anonymous requests cannot hold the slots.
	if status, msg := authorize(r, a.settings.TokenFile, ErrNotConfigured); status != 0 {
		writeRefusal(w, status, msg)
		return
	}
	select {
	case a.settingsSlots <- struct{}{}:
		defer func() { <-a.settingsSlots }()
	default:
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonBusy})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), settingsTimeout)
	defer cancel()
	name := r.PathValue("name")
	if r.Method == http.MethodPut {
		a.putSettings(ctx, w, r, name)
		return
	}
	got, err := a.settings.Store.ProjectSettings(ctx, name)
	writeSettings(w, got, err)
}

// authorize returns 0 when r carries the token in tokenFile, else the
// status and error to answer: 401 without it or with another, 503 with
// notConfigured when the token file cannot be read or is empty.
func authorize(r *http.Request, tokenFile, notConfigured string) (int, string) {
	b, err := os.ReadFile(tokenFile)
	token := strings.TrimRight(string(b), "\r\n")
	if err != nil || token == "" {
		return http.StatusServiceUnavailable, notConfigured
	}
	got, ok := cutBearer(r.Header.Get("Authorization"))
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
		return http.StatusUnauthorized, ErrUnauthorized
	}
	return 0, ""
}

// writeRefusal answers authorize's refusal, a 401 with its challenge.
func writeRefusal(w http.ResponseWriter, status int, msg string) {
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	writeJSON(w, status, Error{Error: msg})
}

// cutBearer returns the credentials of a Bearer Authorization header,
// its scheme matched case-insensitively (RFC 7235).
func cutBearer(header string) (string, bool) {
	if len(header) < len(bearerPrefix) || !strings.EqualFold(header[:len(bearerPrefix)], bearerPrefix) {
		return "", false
	}
	return header[len(bearerPrefix):], true
}

// putSettings replaces project name's settings with r's body once it is
// complete and valid.
func (a *API) putSettings(ctx context.Context, w http.ResponseWriter, r *http.Request, name string) {
	edit, status, err := decodeEdit(w, r)
	if err != nil {
		writeJSON(w, status, Error{Error: err.Error()})
		return
	}
	p := store.ProjectSettings{Project: name, DefaultAgent: *edit.DefaultAgent,
		DefaultMode: store.TaskMode(*edit.DefaultMode), DefaultEffort: *edit.DefaultEffort,
		Reviewers: *edit.Reviewers, ConcurrencySlots: *edit.ConcurrencySlots}
	if err := settings.Validate(a.settings.Routing, p); err != nil {
		writeJSON(w, http.StatusBadRequest, Error{Error: err.Error()})
		return
	}
	got, err := a.settings.Store.UpdateProjectSettings(ctx, p)
	writeSettings(w, got, err)
}

// decodeEdit reads a PUT body: one JSON object of settingsEdit's fields,
// all of them and nothing else; 413 past maxSettingsBody, 400 otherwise.
func decodeEdit(w http.ResponseWriter, r *http.Request) (settingsEdit, int, error) {
	var edit settingsEdit
	if status, err := decodeBody(w, r, maxSettingsBody, &edit); err != nil {
		return edit, status, err
	}
	if missing := edit.missing(); missing != "" {
		return edit, http.StatusBadRequest, fmt.Errorf("invalid body: %s is required", missing)
	}
	return edit, 0, nil
}

// decodeBody reads r's body into v: one JSON object of v's fields and
// nothing else; 413 past limit, 400 otherwise.
func decodeBody(w http.ResponseWriter, r *http.Request, limit int64, v any) (int, error) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err == nil {
		switch _, tail := dec.Token(); {
		case errors.As(tail, new(*http.MaxBytesError)):
			err = tail
		case !errors.Is(tail, io.EOF):
			err = errors.New("content after the JSON object")
		}
	}
	if maxErr := (*http.MaxBytesError)(nil); errors.As(err, &maxErr) {
		return http.StatusRequestEntityTooLarge, errors.New(ErrBodyTooLarge)
	}
	if err != nil {
		return http.StatusBadRequest, fmt.Errorf("invalid body: %w", err)
	}
	return 0, nil
}

// missing names the first field the edit lacks, "" when it has all.
func (e settingsEdit) missing() string {
	switch {
	case e.DefaultAgent == nil:
		return "default_agent"
	case e.DefaultMode == nil:
		return "default_mode"
	case e.DefaultEffort == nil:
		return "default_effort"
	case e.Reviewers == nil:
		return "reviewers"
	case e.ConcurrencySlots == nil:
		return "concurrency_slots"
	}
	return ""
}

// writeSettings answers a store read or write: the settings, 404 for a
// project without any, 503 when the database failed.
func writeSettings(w http.ResponseWriter, p store.ProjectSettings, err error) {
	switch {
	case errors.Is(err, store.ErrNoProjectSettings):
		writeJSON(w, http.StatusNotFound, Error{Error: ErrNoProject})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonDatabase})
	default:
		reviewers := p.Reviewers
		if reviewers == nil {
			reviewers = []string{}
		}
		writeJSON(w, http.StatusOK, ProjectSettings{Project: p.Project, DefaultAgent: p.DefaultAgent,
			DefaultMode: string(p.DefaultMode), DefaultEffort: p.DefaultEffort, Reviewers: reviewers,
			ConcurrencySlots: p.ConcurrencySlots, UpdatedAt: p.UpdatedAt})
	}
}
