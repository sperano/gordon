package apiv2

import (
	"context"
	"net/http"
)

// HeaderUsername carries the caller's Authentik username. The gateway's
// forward-auth sets it; the v2 listener trusts it because only the
// gateway's proxies and Gordon's own pods can reach that listener
// (Hollingsworth's NetworkPolicy), so Gordon verifies no token itself.
const HeaderUsername = "X-authentik-username"

// Identity refusals, the error of their body.
const (
	ErrAPINotConfigured = "v2 API not configured"
	ErrNoIdentity       = "no authenticated identity"
	ErrForbidden        = "forbidden"
)

// callerKey is the request context key of the authenticated caller.
type callerKey struct{}

// WithCaller returns ctx carrying user as the authenticated caller.
func WithCaller(ctx context.Context, user string) context.Context {
	return context.WithValue(ctx, callerKey{}, user)
}

// Caller is the authenticated caller ctx carries, "" without one.
func Caller(ctx context.Context) string {
	user, _ := ctx.Value(callerKey{}).(string)
	return user
}

// WithOwner sets the only identity every route but health answers; with
// none (the default) they answer 503.
func (a *API) WithOwner(owner string) *API {
	a.owner = owner
	return a
}

// requireOwner lets health through and every other request only when
// HeaderUsername names the owner, the caller then in its context: 503
// while no owner is configured, 401 without exactly one non-empty
// username, 403 for anyone else.
func (a *API) requireOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == PathHealth {
			next.ServeHTTP(w, r)
			return
		}
		if a.owner == "" {
			writeJSON(w, http.StatusServiceUnavailable, Error{Error: ErrAPINotConfigured})
			return
		}
		users := r.Header.Values(HeaderUsername)
		if len(users) != 1 || users[0] == "" {
			writeJSON(w, http.StatusUnauthorized, Error{Error: ErrNoIdentity})
			return
		}
		if users[0] != a.owner {
			writeJSON(w, http.StatusForbidden, Error{Error: ErrForbidden})
			return
		}
		next.ServeHTTP(w, r.WithContext(WithCaller(r.Context(), users[0])))
	})
}
