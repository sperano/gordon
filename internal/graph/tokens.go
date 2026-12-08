package graph

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/apitoken"
	"github.com/sperano/gordon/internal/store"
)

// MaxListedEndedTokens is the most revoked or expired tokens apiTokens
// lists, after every live one (store.APITokens): a live token is never
// left out, so it can always be revoked.
const MaxListedEndedTokens = 100

// Expiry bounds in days, as the schema takes them.
const (
	DefaultTokenDays = int(apitoken.DefaultLifetime / apitoken.Day)
	MaxTokenDays     = int(apitoken.MaxLifetime / apitoken.Day)
	MinTokenDays     = int(apitoken.MinLifetime / apitoken.Day)
)

// TokensOffReason is why minting is refused while the deployment serves
// no token listener.
const TokensOffReason = "API tokens are off: this deployment serves no token listener (GORDON_API_LISTEN_ADDR is unset)"

// Refusals of the token mutations, the caller's own mistakes.
var (
	ErrTokensOff      = errors.New(TokensOffReason)
	ErrBadTokenName   = fmt.Errorf("a token's name must be 1 to %d bytes of text, without control characters", apitoken.MaxNameBytes)
	ErrBadTokenExpiry = fmt.Errorf("expiresInDays must be %d to %d", MinTokenDays, MaxTokenDays)
	ErrTokenNameTaken = errors.New("a live token already has this name: revoke it, or pick another name")
	ErrNoToken        = errors.New("no such API token")
)

// TokenStore is what the token fields read and write: the web role's
// rights on api_tokens.
type TokenStore interface {
	MintAPIToken(ctx context.Context, owner, name string, hash []byte, lifetime time.Duration) (store.APIToken, error)
	APITokens(ctx context.Context, owner string, endedLimit int) ([]store.APIToken, error)
	RevokeAPIToken(ctx context.Context, owner string, id int64) (store.APIToken, error)
}

// apiTokens is the owner's token section.
func (r *Resolver) apiTokens(ctx context.Context) (*APITokens, error) {
	list, err := r.Store.APITokens(ctx, r.Owner, MaxListedEndedTokens)
	if err != nil {
		return nil, err
	}
	out := &APITokens{Enabled: r.TokensEnabled, DefaultExpiryDays: DefaultTokenDays, MaxExpiryDays: MaxTokenDays,
		Prefix: apitoken.Prefix, Tokens: make([]APIToken, len(list))}
	if !r.TokensEnabled {
		out.DisabledReason = optional(TokensOffReason)
	}
	for i, t := range list {
		out.Tokens[i] = tokenOf(t)
	}
	return out, nil
}

// mintAPIToken mints a token of the owner: refused while tokens are off,
// for a bad name or expiry, or a name a live token has.
func (r *Resolver) mintAPIToken(ctx context.Context, name string, days *int) (*MintedAPIToken, error) {
	if !r.TokensEnabled {
		return nil, ErrTokensOff
	}
	name = strings.TrimSpace(name)
	if !validTokenName(name) {
		return nil, ErrBadTokenName
	}
	n := DefaultTokenDays
	if days != nil {
		n = *days
	}
	if n < MinTokenDays || n > MaxTokenDays {
		return nil, ErrBadTokenExpiry
	}
	tok, err := apitoken.New()
	if err != nil {
		return nil, err
	}
	t, err := r.Store.MintAPIToken(ctx, r.Owner, name, tok.Hash, time.Duration(n)*apitoken.Day)
	if errors.Is(err, store.ErrAPITokenNameTaken) {
		return nil, ErrTokenNameTaken
	}
	if err != nil {
		return nil, err
	}
	minted := tokenOf(t)
	return &MintedAPIToken{Token: &minted, Secret: tok.Secret}, nil
}

// revokeAPIToken revokes the owner's token id.
func (r *Resolver) revokeAPIToken(ctx context.Context, id ID) (*APIToken, error) {
	t, err := r.Store.RevokeAPIToken(ctx, r.Owner, int64(id))
	if errors.Is(err, store.ErrNoAPIToken) {
		return nil, ErrNoToken
	}
	if err != nil {
		return nil, err
	}
	out := tokenOf(t)
	return &out, nil
}

// validTokenName reports whether name (trimmed) is 1 to
// apitoken.MaxNameBytes of UTF-8 text without control characters.
func validTokenName(name string) bool {
	if name == "" || len(name) > apitoken.MaxNameBytes || !utf8.ValidString(name) {
		return false
	}
	return !strings.ContainsFunc(name, unicode.IsControl)
}

func tokenOf(t store.APIToken) APIToken {
	return APIToken{ID: ID(t.ID), Name: t.Name, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt,
		LastUsedAt: t.LastUsedAt, RevokedAt: t.RevokedAt}
}
