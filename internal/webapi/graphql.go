package webapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/onboard"
	"github.com/sperano/gordon/internal/settings"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/webtiming"
)

const (
	// maxQueries bounds the GraphQL requests in flight: each one reads
	// the database.
	maxQueries = 8
	// queryTimeout bounds one request's database round trips.
	queryTimeout = 10 * time.Second
	// MaxQueryBytes is the largest request body read.
	MaxQueryBytes = 64 << 10
	// MaxComplexity bounds a query's fields plus the rows its fields can
	// read (graph.NewConfig's weights), aliases included, so one request
	// cannot fan out into an unbounded number of reads: room for a board
	// with its pull requests, queue blockers and planning badges
	// (graph.BoardRows, graph.BoardPullRequestRows, graph.BoardQueueBlockerRows,
	// graph.BoardPlanningRows) or a few full transcript pages, not for
	// dozens. Raised from 7600 (itself raised from 6600 for the board's
	// blocked lane, from 6000 for the kanban board's queueBlockers and
	// planning fields, and from 5000 for pull request links) for
	// queueBlockers reading the Backlog and Waiting on you columns.
	MaxComplexity = 8000
)

// newGraphQL serves the schema over POST with a JSON body only (no GET,
// so a cross-site form or link cannot run a query or a mutation: a
// cross-origin JSON POST needs a CORS preflight, which nothing answers),
// with introspection for the client's tooling and the complexity bound:
// query answers one JSON body (transport.POST), stream answers server-sent
// events (transport.SSE: a subscription, or any operation sent with
// Accept: text/event-stream), with a comment every keepalive; sse is
// the transport stream serves.
func newGraphQL(c Config, keepalive time.Duration) (query, stream http.Handler, sse transport.SSE) {
	r := &graph.Resolver{Store: c.Store, Routing: c.Routing, Owner: c.Owner, OnboardProject: c.OnboardProject,
		TokensEnabled: c.TokensEnabled, Usage: c.Usage, Choices: c.Choices, Pods: c.Pods,
		BuildsTicker: c.BuildsTicker, WebPushKey: c.WebPushKey}
	schema := graph.NewExecutableSchema(graph.NewConfig(r))
	serve := func(t graphql.Transport) http.Handler {
		srv := handler.New(schema)
		srv.AddTransport(t)
		srv.Use(extension.Introspection{})
		srv.Use(extension.FixedComplexityLimit(MaxComplexity))
		srv.SetErrorPresenter(presenter(c.Log))
		srv.AroundOperations(recordOperation)
		return srv
	}
	sse = transport.SSE{KeepAlivePingInterval: keepalive}
	return serve(transport.POST{}), serve(sse), sse
}

// recordOperation records the operation's name for the request's
// timing (webtiming.SetOperation): the parsed operation's, so only a
// name the query declares, never free text from the request.
func recordOperation(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
	if oc := graphql.GetOperationContext(ctx); oc.Operation != nil {
		webtiming.SetOperation(ctx, oc.Operation.Name)
	}
	return next(ctx)
}

// callerErrors are the caller's own mistakes: a bad id, limit, project
// or command key, a command on no task (or relating to none), a
// createTask in no configured project, arguments the command refuses,
// settings the configuration refuses, an edit of settings not seeded yet
// or changed since they were read, a new project's refused answers, an
// onboardProject while the form is off, the token fields' refusals
// (a token calling them, minting while tokens are off, a bad name or
// expiry, a name taken, an unknown token), a bad build id or build
// Task name, a snooze's refusals (its
// arguments, a past end, no open blocker, a closed task), an edit
// of an archived task (its description, priority or tags) or of a
// planned or started task's description, a tag's
// refusals (a bad name or color, too many on a task, no such tag, a
// name taken), a push subscription's refusals (web push off, a bad
// subscription, too many), a page view's (a route too long or
// unknown), and a chat read mark on a task that is no chat.
var callerErrors = []error{graph.ErrBadID, graph.ErrBadLimit, graph.ErrBadProject, graph.ErrBadKey, graph.ErrNoTask,
	graph.ErrNoOtherTask, graph.ErrUnknownProject, graph.ErrBadCommand, settings.ErrInvalid, graph.ErrNoSettings,
	graph.ErrSettingsChanged, onboard.ErrInvalid, graph.ErrOnboardingOff, graph.ErrForwardAuthOnly, graph.ErrTokensOff,
	graph.ErrBadTokenName, graph.ErrBadTokenExpiry, graph.ErrTokenNameTaken, graph.ErrNoToken, graph.ErrBadBuildID,
	graph.ErrBadTaskName, graph.ErrSnoozeChoice, graph.ErrSnoozeDays, graph.ErrSnoozePast, graph.ErrNoOpenBlocker,
	graph.ErrTaskClosed, graph.ErrDescriptionArchived, graph.ErrDescriptionLocked, graph.ErrWebPushOff, graph.ErrBadSubscription,
	graph.ErrTooManySubscriptions, store.ErrBadTag, store.ErrBadTagColor, store.ErrTooManyTags, store.ErrNoTag,
	store.ErrTagExists, graph.ErrRouteTooLong, graph.ErrUnknownRoute, graph.ErrNotChat}

// presenter shows the caller's own mistakes (callerErrors, a query the
// schema refuses) as they are, and any other failure (the database) as
// ErrUnavailable, logged: its message can carry SQL.
func presenter(log *slog.Logger) graphql.ErrorPresenterFunc {
	return func(ctx context.Context, err error) *gqlerror.Error {
		if slices.ContainsFunc(callerErrors, func(e error) bool { return errors.Is(err, e) }) {
			return graphql.DefaultErrorPresenter(ctx, err)
		}
		var gqlErr *gqlerror.Error
		if errors.As(err, &gqlErr) && gqlErr.Unwrap() == nil {
			return graphql.DefaultErrorPresenter(ctx, err)
		}
		log.Warn("graphql request failed", "error", err)
		return graphql.DefaultErrorPresenter(ctx, errors.New(ErrUnavailable))
	}
}

// query serves PathGraphQL: POST only, at most maxQueries at once; a
// request accepting text/event-stream is a stream (subscribe).
func (a *API) query(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, ErrMethodNotAllowed)
		return
	}
	if r.ContentLength > MaxQueryBytes {
		writeError(w, http.StatusRequestEntityTooLarge, ErrTooLarge)
		return
	}
	if wantsStream(r) {
		a.subscribe(w, r)
		return
	}
	if !acquire(a.querySlots) {
		writeError(w, http.StatusServiceUnavailable, ErrBusy)
		return
	}
	defer func() { <-a.querySlots }()
	ctx, cancel := context.WithTimeout(r.Context(), queryTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	// A body without a length is cut at the same size; the transport
	// then answers its own error.
	r.Body = http.MaxBytesReader(w, r.Body, MaxQueryBytes)
	w.Header().Set("Cache-Control", "no-store")
	a.graphql.ServeHTTP(w, r)
}
