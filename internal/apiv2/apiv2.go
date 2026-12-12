// Package apiv2 is Gordon's /v2/ API tree, served by the receiver beside
// the frozen v1 webhook routes. It uses the same store as v1 (one
// database, v2's tables on their own migration track), so a task exists
// once whichever path touches it. It serves the health endpoint and, when
// configured, each project's settings (WithSettings), each task's
// transcript (WithTranscript), and each task's status and model-free
// commands (WithTasks) to the owner alone (WithOwner), identified by the
// Authentik forward-auth header (HeaderUsername).
package apiv2

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// Routes of the tree.
const (
	Prefix     = "/v2/"
	PathHealth = Prefix + "health"
)

const (
	// checkTimeout bounds one health check's database round trips.
	checkTimeout = 2 * time.Second
	// maxChecks bounds the health checks in flight: the endpoint is
	// unauthenticated and each one queries the database.
	maxChecks = 4
	// apiName is what the health body reports as its API.
	apiName = "v2"
)

// Health statuses and reasons, part of the health body.
const (
	StatusOK          = "ok"
	StatusUnavailable = "unavailable"
	ReasonBusy        = "busy"
	ReasonDatabase    = "database unavailable"
	ReasonUnmigrated  = "schema not migrated"
	ReasonBehind      = "schema behind"
)

// Schema is what the health check reads from the store.
type Schema interface {
	Ping(ctx context.Context) error
	SchemaVersions(ctx context.Context) (store.Versions, error)
}

// API serves the /v2/ tree.
type API struct {
	store  Schema
	build  string
	checks chan struct{}
	// owner is the only caller of the routes but health, "" while none
	// is configured.
	owner string
	// settings is nil while the settings routes are not configured.
	settings      *SettingsConfig
	settingsSlots chan struct{}
	// transcript is nil while the transcript route is not configured.
	transcript      *TranscriptConfig
	transcriptSlots chan struct{}
	// tasks is nil while the task status and command routes are not
	// configured.
	tasks     *TasksConfig
	taskSlots chan struct{}
	chat      *ChatConfig
	chatSlots chan struct{}
}

// New returns the tree reading s, reporting build as its version.
func New(s Schema, build string) *API {
	return &API{store: s, build: build, checks: make(chan struct{}, maxChecks),
		settingsSlots: make(chan struct{}, maxSettingsRequests), transcriptSlots: make(chan struct{}, maxTranscriptRequests),
		taskSlots: make(chan struct{}, maxTaskRequests), chatSlots: make(chan struct{}, maxChatRequests)}
}

// WithSettings enables the project settings routes; without it they
// answer 503.
func (a *API) WithSettings(c SettingsConfig) *API {
	a.settings = &c
	return a
}

// Health is the body of GET /v2/health.
type Health struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	API    string `json:"api"`
	Build  string `json:"build"`
	// Schema is the database's version per migration track, absent when
	// it could not be read; Required is this binary's.
	Schema   *store.Versions `json:"schema,omitempty"`
	Required store.Versions  `json:"required"`
}

// Error is the body of every other answer that is not a success.
type Error struct {
	Error string `json:"error"`
}

// Handler routes the tree behind the owner check (requireOwner): mount
// it on Prefix.
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(PathHealth, a.health)
	mux.HandleFunc(PathProjectSettings, a.projectSettings)
	mux.HandleFunc(PathTaskTranscript, a.taskTranscript)
	mux.HandleFunc(PathTask, a.taskStatus)
	mux.HandleFunc(PathTaskCommands, a.taskCommand)
	mux.HandleFunc(PathChat, a.chatRoute)
	mux.HandleFunc(Prefix, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, Error{Error: "not found"})
	})
	return a.requireOwner(mux)
}

// health answers 200 when the database answers and each migration track
// is at least this binary's, 503 otherwise, with the versions it read.
func (a *API) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeJSON(w, http.StatusMethodNotAllowed, Error{Error: "method not allowed"})
		return
	}
	h := Health{API: apiName, Build: a.build, Required: store.LatestVersions()}
	select {
	case a.checks <- struct{}{}:
		defer func() { <-a.checks }()
	default:
		h.Status, h.Reason = StatusUnavailable, ReasonBusy
		writeJSON(w, http.StatusServiceUnavailable, h)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), checkTimeout)
	defer cancel()
	h.Status, h.Reason = StatusUnavailable, a.check(ctx, &h)
	status := http.StatusServiceUnavailable
	if h.Reason == "" {
		h.Status, status = StatusOK, http.StatusOK
	}
	writeJSON(w, status, h)
}

// check fills h's schema versions and returns why the tree is not
// healthy, "" when it is.
func (a *API) check(ctx context.Context, h *Health) string {
	if err := a.store.Ping(ctx); err != nil {
		return ReasonDatabase
	}
	v, err := a.store.SchemaVersions(ctx)
	if errors.Is(err, store.ErrUnmigrated) {
		return ReasonUnmigrated
	}
	if err != nil {
		return ReasonDatabase
	}
	h.Schema = &v
	if v.V1 < h.Required.V1 || v.V2 < h.Required.V2 {
		return ReasonBehind
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body) //nolint:errcheck // the client went away
}
