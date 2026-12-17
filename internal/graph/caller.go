package graph

import (
	"context"
	"errors"

	"github.com/99designs/gqlgen/graphql"
)

// Via is how the API authenticated a request's caller.
type Via int

// The ways a caller is authenticated. The zero value is none: a request
// whose context carries no Caller is no one's.
const (
	ViaNone Via = iota
	// ViaForwardAuth is the web app's: Authentik's forward auth in front
	// of the web listener named the owner.
	ViaForwardAuth
	// ViaToken is a native client's: an API token on the token listener.
	ViaToken
)

// Caller is who a request acts as, and how that was established.
type Caller struct {
	User string
	Via  Via
	// TokenID is the API token's id, for ViaToken.
	TokenID int64
}

type callerKey struct{}

// WithCaller is ctx carrying c: the web API sets it once it has
// authenticated the request, before any resolver runs.
func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// CallerOf is the caller ctx carries; the zero Caller (ViaNone) without
// one.
func CallerOf(ctx context.Context) Caller {
	c, _ := ctx.Value(callerKey{}).(Caller)
	return c
}

// ErrForwardAuthOnly refuses a token caller a field only the web app may
// call (@forwardAuthOnly).
var ErrForwardAuthOnly = errors.New("only the web app may call this: an API token cannot")

// forwardAuthOnly implements @forwardAuthOnly, the one place a token's
// scope is narrowed. A token acts as the owner on every query and
// mutation the web app can call (reads, every task command, task
// creation, settings edits, onboarding) except the fields carrying the
// directive: the token management fields, so a leaked token cannot mint
// its own successors, list the owner's others or revoke them, and the web
// push subscriptions, so it cannot point the worker's pushes at a host of
// its choosing (nor remove the owner's browsers). It admits
// only a forward-authenticated caller, so a context without a Caller (no
// authentication ran) is refused too.
func forwardAuthOnly(ctx context.Context, _ any, next graphql.Resolver) (any, error) {
	if CallerOf(ctx).Via != ViaForwardAuth {
		return nil, ErrForwardAuthOnly
	}
	return next(ctx)
}
