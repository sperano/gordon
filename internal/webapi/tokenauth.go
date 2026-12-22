package webapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/apitoken"
	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/store"
)

// LastUseResolution is how stale a token's recorded last use may get: a
// request writes it only when it is older, so a busy token costs one
// write per LastUseResolution, not one per request.
const LastUseResolution = 5 * time.Minute

// Token listener refusals, the error of their {"error"} body.
const (
	ErrBadToken = "missing, invalid, expired or revoked API token"
	ErrBrowser  = "browser requests are refused on the token listener: use the web app"
	ErrTooMany  = "too many failed authentications from this client: retry later"
)

// authentikPrefix starts every header the forward auth sets (canonical
// form): the token listener drops them all before anything reads one.
const authentikPrefix = "X-Authentik-"

// browserHeaders are what a browser adds to a cross-site or scripted
// request (Origin on every CORS or POST request, the Fetch Metadata
// headers on every request): a native client sends none, so any of them
// refuses the request.
var browserHeaders = []string{"Origin", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest"}

// bearerScheme is the only Authorization scheme taken (RFC 6750),
// compared without case.
const bearerScheme = "bearer"

// Failure reasons, logged (never the token).
const (
	reasonMissing   = "no bearer token"
	reasonMalformed = "malformed token"
	reasonUnknown   = "unknown token"
	reasonRevoked   = "revoked token"
	reasonExpired   = "expired token"
	reasonOwner     = "token of another owner"
)

// TokenHandler routes the API for the token listener: the same routes as
// Handler, for native clients, authenticated by an API token in
// Authorization: Bearer only. It never trusts the forward auth's
// headers (it deletes every X-Authentik-* header first), refuses browser
// requests, and refuses a client whose own authentications kept failing
// (failureLimiter) before reading its token; a client refused only
// because other clients' failures spent the shared overflow count still
// has its token looked up, and is refused only if that fails. A token is
// read from the database on every request, so a revocation holds at
// once; an event stream it opened checks it again at every poll.
func (a *API) TokenHandler() http.Handler {
	routes := a.routes()
	return headers(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dropAuthentik(r.Header)
		if browser(r.Header) {
			writeError(w, http.StatusForbidden, ErrBrowser)
			return
		}
		if a.cfg.Owner == "" {
			writeError(w, http.StatusServiceUnavailable, ErrNotConfigured)
			return
		}
		c, check, ok := a.authorize(w, r)
		if !ok {
			return
		}
		// Which token acted: its id, never the token or its digest.
		a.cfg.Log.Info("API token request", "token_id", c.TokenID, "method", r.Method, "path", r.URL.Path)
		ctx := withTokenCheck(graph.WithCaller(r.Context(), c), check)
		routes.ServeHTTP(w, r.WithContext(ctx))
	}))
}

// authorize checks r's source against its failure budget and looks its
// token up, holding one of maxAuthentications slots (refused busy when
// none is free): it answers the refusal itself and reports ok false, or
// returns the caller and its check. The lookup is bounded by authTimeout.
// The budget is read and a failure
// counted within the slot, so concurrent requests of one source run
// fewer than maxAuthentications lookups past its budget in a window.
func (a *API) authorize(w http.ResponseWriter, r *http.Request) (graph.Caller, tokenCheck, bool) {
	if !acquire(a.authSlots) {
		writeError(w, http.StatusServiceUnavailable, ErrBusy)
		return graph.Caller{}, nil, false
	}
	defer func() { <-a.authSlots }()
	source := a.cfg.Proxies.Client(r)
	wait, v := a.failures.check(source)
	if v == verdictBlocked {
		tooMany(w, wait)
		return graph.Caller{}, nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), authTimeout)
	defer cancel()
	c, check, reason, err := a.authenticate(ctx, r.Header)
	switch {
	case err != nil:
		a.cfg.Log.Warn("API token lookup failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, ErrUnavailable)
	case reason != "" && v == verdictShared:
		a.failed(source, reason, c.TokenID)
		tooMany(w, wait)
	case reason != "":
		a.failed(source, reason, c.TokenID)
		w.Header().Set("WWW-Authenticate", `Bearer realm="gordon"`)
		writeError(w, http.StatusUnauthorized, ErrBadToken)
	default:
		return c, check, true
	}
	return graph.Caller{}, nil, false
}

// dropAuthentik deletes every forward-auth header: on the token listener
// nothing in front of Gordon vouches for them.
func dropAuthentik(h http.Header) {
	for k := range h {
		if strings.HasPrefix(http.CanonicalHeaderKey(k), authentikPrefix) {
			delete(h, k)
		}
	}
}

// browser reports whether h carries a header only a browser sends.
func browser(h http.Header) bool {
	for _, k := range browserHeaders {
		if len(h.Values(k)) > 0 {
			return true
		}
	}
	return false
}

// bearer is the token of exactly one Authorization header of the Bearer
// scheme; "" otherwise.
func bearer(h http.Header) string {
	values := h.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, bearerScheme) {
		return ""
	}
	return strings.TrimSpace(token)
}

// authenticate reads h's bearer token: the owner's caller and the check
// that the token still holds, or the reason it is refused (c.TokenID set
// when the token was found). err is the database's.
func (a *API) authenticate(ctx context.Context, h http.Header) (c graph.Caller, check tokenCheck, reason string, err error) {
	secret := bearer(h)
	switch {
	case secret == "":
		return c, nil, reasonMissing, nil
	case !apitoken.WellFormed(secret):
		return c, nil, reasonMalformed, nil
	}
	hash := apitoken.Hash(secret)
	check = func(ctx context.Context) (string, error) { return a.lookup(ctx, hash) }
	got, err := a.cfg.Store.AuthenticateAPIToken(ctx, hash, LastUseResolution)
	if errors.Is(err, store.ErrNoAPIToken) {
		return c, nil, reasonUnknown, nil
	}
	if err != nil {
		return c, nil, "", err
	}
	c = graph.Caller{User: got.Owner, Via: graph.ViaToken, TokenID: got.ID}
	if reason = a.refusal(got, hash); reason != "" {
		return c, nil, reason, nil
	}
	return c, check, "", nil
}

// lookup is the reason the token of digest hash is refused now ("" while
// it holds); err is the database's.
func (a *API) lookup(ctx context.Context, hash []byte) (string, error) {
	got, err := a.cfg.Store.AuthenticateAPIToken(ctx, hash, LastUseResolution)
	if errors.Is(err, store.ErrNoAPIToken) {
		return reasonUnknown, nil
	}
	if err != nil {
		return "", err
	}
	return a.refusal(got, hash), nil
}

// refusal is why a found token is refused, "" for none: it must be the
// owner's, live, and its stored digest must equal hash (compared in
// constant time, though the lookup already matched it).
func (a *API) refusal(got store.APITokenAuth, hash []byte) string {
	switch {
	case !apitoken.Equal(got.Hash, hash):
		return reasonUnknown
	case got.Revoked:
		return reasonRevoked
	case got.Expired:
		return reasonExpired
	case got.Owner != a.cfg.Owner:
		return reasonOwner
	}
	return ""
}

// tokenCheck says why the request's token is refused now ("" while it
// holds).
type tokenCheck func(ctx context.Context) (string, error)

type tokenCheckKey struct{}

func withTokenCheck(ctx context.Context, check tokenCheck) context.Context {
	return context.WithValue(ctx, tokenCheckKey{}, check)
}

// errTokenEnded ends an event stream whose token no longer holds.
var errTokenEnded = errors.New("the stream's API token no longer holds")

// stillAuthorized checks ctx's token again, for a stream every
// TokenRecheckInterval:
// errTokenEnded once it is refused; nil for a forward-auth request, which
// has no token.
func stillAuthorized(ctx context.Context) error {
	check, ok := ctx.Value(tokenCheckKey{}).(tokenCheck)
	if !ok {
		return nil
	}
	reason, err := check(ctx)
	if err != nil {
		return err
	}
	if reason != "" {
		return errTokenEnded
	}
	return nil
}
