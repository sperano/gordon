// Package webapi is the web app's API, served by the web mode beside the
// app on the same origin: the GraphQL API (internal/graph: the reads and
// the model-free commands) at PathGraphQL, one
// server-sent event stream per task at PathTaskEvents and the imported
// attachments' content at PathAttachment. It trusts the forward auth in front of the mode for
// the caller's identity (OwnerHeader) and answers only the owner.
package webapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/graph"
)

// Routes of the API.
const (
	Prefix         = "/api/"
	PathGraphQL    = Prefix + "graphql"
	PathTaskEvents = Prefix + "tasks/{id}/events"
)

// OwnerHeader names the caller: the forward auth (Authentik) sets it, and
// the NetworkPolicy in front of the mode admits only its proxies.
const OwnerHeader = "X-authentik-username"

// Refusals, the error of their {"error"} body.
const (
	ErrNotConfigured    = "API not configured"
	ErrUnauthenticated  = "no authenticated user"
	ErrForbidden        = "not the owner"
	ErrNotFound         = "not found"
	ErrMethodNotAllowed = "method not allowed"
	ErrBusy             = "busy"
	ErrTooLarge         = "request body too large"
	ErrUnavailable      = "database unavailable"
)

// Config is the API's: the store it reads and the owner, the only user
// it answers ("" answers nobody), and the routing configuration's
// project names, the projects a task may be created in.
type Config struct {
	Store graph.Store
	// Attachments serves the imported attachments' content; nil answers
	// every one not found.
	Attachments Attachments
	Owner       string
	Projects    []string
	// ParallelProjects are the names of the projects whose chains run
	// their subtasks in parallel.
	ParallelProjects []string
	// FanOutProjects are the names of the projects with at least two ask
	// Sessions: the only ones a fan-out may ask.
	FanOutProjects []string
	Log            *slog.Logger
}

// API serves the web app's API.
type API struct {
	cfg         Config
	graphql     http.Handler
	querySlots  chan struct{}
	streamSlots chan struct{}
	// newTicker paces the event streams (time.NewTicker but in tests).
	newTicker func(time.Duration) ticker
	// done closes on Shutdown: every open stream ends.
	done     chan struct{}
	shutdown sync.Once
}

// New returns the API reading c.Store.
func New(c Config) *API {
	if c.Log == nil {
		c.Log = slog.New(slog.DiscardHandler)
	}
	return &API{cfg: c, graphql: newGraphQL(c),
		querySlots: make(chan struct{}, maxQueries), streamSlots: make(chan struct{}, maxStreams),
		newTicker: realTicker, done: make(chan struct{})}
}

// Shutdown ends every open event stream, and each later one at its first
// tick: http.Server.Shutdown waits for handlers but does not cancel
// their requests, so the server calls it (RegisterOnShutdown) for its
// streams to end within the grace. Safe to call more than once.
func (a *API) Shutdown() {
	a.shutdown.Do(func() { close(a.done) })
}

// Handler routes the API: mount it on Prefix. Every route needs the
// owner.
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(PathGraphQL, a.query)
	mux.HandleFunc(PathTaskEvents, a.taskEvents)
	mux.HandleFunc(PathAttachment, a.attachment)
	mux.HandleFunc(Prefix, func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, ErrNotFound)
	})
	return headers(a.owner(mux))
}

// headers sets the answers' common headers: none is a page, so no
// browser may sniff one into HTML.
func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// Off answers every request under Prefix 503 ErrNotConfigured: the mode
// without a database.
func Off() http.Handler {
	return headers(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusServiceUnavailable, ErrNotConfigured)
	}))
}

// owner answers only requests naming the owner in exactly one non-empty
// OwnerHeader: 401 without one, 403 for anyone else, 503 while no owner
// is configured.
func (a *API) owner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a.cfg.Owner == "" {
			writeError(w, http.StatusServiceUnavailable, ErrNotConfigured)
			return
		}
		users := r.Header.Values(OwnerHeader)
		switch {
		case len(users) != 1 || users[0] == "":
			writeError(w, http.StatusUnauthorized, ErrUnauthenticated)
		case users[0] != a.cfg.Owner:
			writeError(w, http.StatusForbidden, ErrForbidden)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

// acquire takes one of slots, false when every one is taken.
func acquire(slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
		return false
	}
}

// errorBody is the body of a refusal.
type errorBody struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(errorBody{Error: msg}) //nolint:errcheck // the client went away
}
