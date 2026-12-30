// Package webapi is the web app's API, served by the web mode beside the
// app on the same origin: the GraphQL API (internal/graph: the reads and
// the model-free commands) at PathGraphQL, one server-sent event stream
// per task at PathTaskEvents, the imported attachments' content at
// PathAttachment and the new-task form's uploads at PathUploads. Handler trusts the forward auth in front of the mode
// for the caller's identity (OwnerHeader) and answers only the owner;
// TokenHandler serves the same routes to native clients on their own
// listener, authenticated by an API token (tokenauth.go) and never by
// OwnerHeader.
package webapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/intake"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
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

// Store is what the API reads and writes: the resolvers' store, the
// token lookup of the token listener, and the image builds of the pods
// page.
type Store interface {
	graph.Store
	AuthenticateAPIToken(ctx context.Context, hash []byte, touchEvery time.Duration) (store.APITokenAuth, error)
	// BuildsByTask are the image builds by Task name, which describe the
	// pods page's image build pods (store.Store.BuildsByTask).
	BuildsByTask(ctx context.Context, names []string) (map[string]store.ImageBuild, error)
	// PlanStampOf is what changes on a task's plan and planning, by its
	// Gordon id: the event stream's event plan (store.Store.PlanStampOf).
	PlanStampOf(ctx context.Context, task int64) (store.PlanStamp, error)
}

// Config is the API's: the store it reads and the owner, the only user
// it answers ("" answers nobody), and the trusted routing configuration,
// whose projects a task may be created in and whose agents, efforts and
// ask lanes a new task's fields are checked against.
type Config struct {
	Store Store
	// Attachments serves the imported attachments' content; nil answers
	// every one not found.
	Attachments Attachments
	// Uploads stores the files attached to a new task; nil answers
	// PathUploads not found.
	Uploads Uploads
	Owner   string
	Routing profile.Config
	// OnboardProject is the configured project the new-project form's
	// onboarding task is created in; "" turns the form off.
	OnboardProject string
	// TokensEnabled is whether the mode serves TokenHandler on a listener
	// of its own: without it no token is minted (graph.ErrTokensOff).
	TokensEnabled bool
	// WebPushKey is the VAPID public key browsers subscribe to the
	// notifications with; "" refuses subscriptions (graph.ErrWebPushOff).
	WebPushKey string
	// Proxies are the trusted proxies in front of the token listener (the
	// gateway's): a failed authentication is charged to the client they
	// forward, not to them.
	Proxies intake.Proxies
	// Usage reads the accounts' usage from their providers; nil answers
	// it null.
	Usage graph.UsageReader
	// Choices are the cores and memory choices newTaskOptions lists.
	Choices graph.Choices
	// Pods reads the agents' namespace's pods (the pods query); nil
	// while the deployment names none.
	Pods graph.PodReader
	// Now is the failure limiter's clock (time.Now when nil).
	Now func() time.Time
	// BuildsTicker is the builds subscription's ticks
	// (graph.Resolver.BuildsTicker); nil ticks every
	// graph.BuildsPollInterval.
	BuildsTicker func() (<-chan time.Time, func())
	// StreamRefused is told the route (RouteTaskEvents,
	// RouteGraphQLStream) of each event stream refused for want of a
	// free stream slot; nil tells nobody.
	StreamRefused func(route string)
	Log           *slog.Logger
}

// API serves the web app's API.
type API struct {
	cfg     Config
	graphql http.Handler
	// graphqlStream serves the GraphQL operations streamed as server-sent
	// events (subscribe).
	graphqlStream http.Handler
	// streamKeepalive is the interval of graphqlStream's keep-alive
	// comments, as its transport was built with.
	streamKeepalive time.Duration
	// streamShut, when set (in tests), is called in subscribe once the
	// stream's writer is shut, before subscribe returns.
	streamShut  func()
	querySlots  chan struct{}
	streamSlots chan struct{}
	// uploadSlots bounds the uploads stored at once.
	uploadSlots chan struct{}
	// newTicker paces the event streams (time.NewTicker but in tests).
	newTicker func(time.Duration) ticker
	// done closes on Shutdown: every open stream ends.
	done     chan struct{}
	shutdown sync.Once
	// failures bounds the token listener's failed authentications.
	failures *failureLimiter
	// authSlots bounds the token listener's lookups in flight.
	authSlots chan struct{}
}

// New returns the API reading c.Store.
func New(c Config) *API {
	if c.Log == nil {
		c.Log = slog.New(slog.DiscardHandler)
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	query, stream, sse := newGraphQL(c, KeepaliveInterval)
	return &API{cfg: c, graphql: query, graphqlStream: stream, streamKeepalive: sse.KeepAlivePingInterval,
		querySlots: make(chan struct{}, maxQueries), streamSlots: make(chan struct{}, maxStreams),
		uploadSlots: make(chan struct{}, maxUploadsInFlight),
		newTicker:   realTicker, done: make(chan struct{}), failures: newFailureLimiter(c.Now),
		authSlots: make(chan struct{}, maxAuthentications)}
}

// Shutdown ends every open event stream, and each later one at its first
// tick: http.Server.Shutdown waits for handlers but does not cancel
// their requests, so the server calls it (RegisterOnShutdown) for its
// streams to end within the grace. Safe to call more than once.
func (a *API) Shutdown() {
	a.shutdown.Do(func() { close(a.done) })
}

// Handler routes the API for the forward-auth listener: mount it on
// Prefix. Every route needs the owner in OwnerHeader; an Authorization
// header is never read here, so a token authenticates nothing on it.
func (a *API) Handler() http.Handler {
	return headers(a.owner(a.routes()))
}

// routes are the API's routes, whatever authenticated the caller.
func (a *API) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(PathGraphQL, a.query)
	mux.HandleFunc(PathTaskEvents, a.taskEvents)
	mux.HandleFunc(PathAttachment, a.attachment)
	mux.HandleFunc(PathUploads, a.upload)
	mux.HandleFunc(Prefix, func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, ErrNotFound)
	})
	return mux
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
// is configured. The owner's requests carry a graph.Caller authenticated
// ViaForwardAuth.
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
			c := graph.Caller{User: users[0], Via: graph.ViaForwardAuth}
			next.ServeHTTP(w, r.WithContext(graph.WithCaller(r.Context(), c)))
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
