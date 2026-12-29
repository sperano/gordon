package apiv2

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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
)

// Settings refusals, the error of their body.
const (
	ErrNotConfigured    = "settings API not configured"
	ErrNoProject        = "project has no settings"
	ErrBodyTooLarge     = "body too large"
	ErrMethodNotAllowed = "method not allowed"
)

// SettingsStore is what the settings routes read and write.
type SettingsStore interface {
	ProjectSettings(ctx context.Context, project string) (store.ProjectSettings, error)
	UpdateProjectSettings(ctx context.Context, p store.ProjectSettings) (store.ProjectSettings, error)
	UpdateProjectSettingsPreservingColor(ctx context.Context, p store.ProjectSettings) (store.ProjectSettings, error)
	GlobalSettings(ctx context.Context) (store.GlobalSettings, error)
	UpdateGlobalSettings(ctx context.Context, g store.GlobalSettings) (store.GlobalSettings, error)
}

// SettingsConfig enables the settings routes: the store and the routing
// configuration edits are checked against.
type SettingsConfig struct {
	Store   SettingsStore
	Routing profile.Config
}

// ProjectSettings is the body of a settings answer. An empty
// DefaultEffort is the agent's own default; ConcurrencySlots 0 is
// unbounded; FixSuggestions is the fix-suggestions flag a new task takes;
// AutoMerge whether a new task whose creation does not say takes auto
// merge, null following the global setting (GlobalSettings);
// DefaultCores and DefaultMemory the project's cores and memory defaults,
// "" following the global ones, which only the web app's settings page
// edits (a PUT keeps them); ChatAgent and PlanAgent the agents of the
// project's ask Sessions that answer its asks and its planning, ""
// following the global ones; an empty UpdatedBy is a row never edited
// since its seed.
type ProjectSettings struct {
	Project          string    `json:"project"`
	Color            string    `json:"color"`
	DefaultAgent     string    `json:"default_agent"`
	DefaultMode      string    `json:"default_mode"`
	DefaultEffort    string    `json:"default_effort"`
	Reviewers        []string  `json:"reviewers"`
	ConcurrencySlots int       `json:"concurrency_slots"`
	FixSuggestions   bool      `json:"fix_suggestions"`
	AutoMerge        *bool     `json:"auto_merge"`
	DefaultCores     string    `json:"default_cores"`
	DefaultMemory    string    `json:"default_memory"`
	ChatAgent        string    `json:"chat_agent"`
	PlanAgent        string    `json:"plan_agent"`
	UpdatedAt        time.Time `json:"updated_at"`
	UpdatedBy        string    `json:"updated_by"`
}

// settingsEdit is a PUT body. Color is optional for clients written before
// project colors; when omitted, the existing color is preserved.
// AutoMerge is required, and may be null (follow the global setting).
// ChatAgent and PlanAgent are optional, for clients written before them,
// but go together: both kept when omitted, "" following the global one.
type settingsEdit struct {
	Color            *string   `json:"color"`
	DefaultAgent     *string   `json:"default_agent"`
	DefaultMode      *string   `json:"default_mode"`
	DefaultEffort    *string   `json:"default_effort"`
	Reviewers        *[]string `json:"reviewers"`
	ConcurrencySlots *int      `json:"concurrency_slots"`
	FixSuggestions   *bool     `json:"fix_suggestions"`
	AutoMerge        nullBool  `json:"auto_merge"`
	ChatAgent        *string   `json:"chat_agent"`
	PlanAgent        *string   `json:"plan_agent"`
}

// sessionAgents are the edit's chat and planning agents; nil (the stored
// ones kept) when it gives none.
func (e settingsEdit) sessionAgents() *store.SessionAgents {
	if e.ChatAgent == nil {
		return nil
	}
	return &store.SessionAgents{Chat: *e.ChatAgent, Plan: *e.PlanAgent}
}

// nullBool is a JSON boolean that may be null, and reports whether the
// body had it at all: a missing key is not a null.
type nullBool struct {
	Set   bool
	Value *bool
}

// UnmarshalJSON reads true, false or null.
func (n *nullBool) UnmarshalJSON(b []byte) error {
	n.Set = true
	return json.Unmarshal(b, &n.Value)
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

// putSettings replaces project name's settings with r's body once it is
// complete and valid, recording the caller as its editor.
func (a *API) putSettings(ctx context.Context, w http.ResponseWriter, r *http.Request, name string) {
	edit, status, err := decodeEdit(w, r)
	if err != nil {
		writeJSON(w, status, Error{Error: err.Error()})
		return
	}
	color := ""
	update := a.settings.Store.UpdateProjectSettingsPreservingColor
	if edit.Color != nil {
		color = *edit.Color
		update = a.settings.Store.UpdateProjectSettings
	}
	p := store.ProjectSettings{Project: name, Color: color, DefaultAgent: *edit.DefaultAgent,
		DefaultMode: store.TaskMode(*edit.DefaultMode), DefaultEffort: *edit.DefaultEffort,
		Reviewers: *edit.Reviewers, ConcurrencySlots: *edit.ConcurrencySlots, FixSuggestions: *edit.FixSuggestions,
		AutoMerge: edit.AutoMerge.Value, SessionAgents: edit.sessionAgents(), UpdatedBy: Caller(r.Context())}
	got, err := settings.Apply(ctx, a.settings.Routing, p, update)
	if errors.Is(err, settings.ErrInvalid) {
		writeJSON(w, http.StatusBadRequest, Error{Error: err.Error()})
		return
	}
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
	case e.FixSuggestions == nil:
		return "fix_suggestions"
	case !e.AutoMerge.Set:
		return "auto_merge"
	case e.ChatAgent == nil && e.PlanAgent != nil:
		return "chat_agent"
	case e.PlanAgent == nil && e.ChatAgent != nil:
		return "plan_agent"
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
		d := resourceDefaults(p.Resources)
		a := sessionAgents(p.SessionAgents)
		writeJSON(w, http.StatusOK, ProjectSettings{Project: p.Project, Color: p.Color, DefaultAgent: p.DefaultAgent,
			DefaultMode: string(p.DefaultMode), DefaultEffort: p.DefaultEffort, Reviewers: reviewers,
			ConcurrencySlots: p.ConcurrencySlots, FixSuggestions: p.FixSuggestions, AutoMerge: p.AutoMerge,
			DefaultCores: d.Cores, DefaultMemory: d.Memory, ChatAgent: a.Chat, PlanAgent: a.Plan,
			UpdatedAt: p.UpdatedAt, UpdatedBy: p.UpdatedBy})
	}
}
