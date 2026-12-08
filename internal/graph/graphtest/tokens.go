package graphtest

import (
	"bytes"
	"context"
	"slices"
	"time"

	"github.com/sperano/gordon/internal/store"
)

// Token is a stored API token with its digest, as api_tokens holds it.
type Token struct {
	store.APIToken
	Hash []byte
}

// tokenEpoch is the time the token methods use while Now is unset, so
// tests need no clock.
var tokenEpoch = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func (s *Store) tokenNow() time.Time {
	if s.Now.IsZero() {
		return tokenEpoch
	}
	return s.Now
}

// MintAPIToken implements graph.Store as store.MintAPIToken does.
func (s *Store) MintAPIToken(_ context.Context, owner, name string, hash []byte, lifetime time.Duration) (store.APIToken, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("MintAPIToken"); err != nil {
		return store.APIToken{}, err
	}
	now := s.tokenNow()
	for _, t := range s.Tokens {
		if t.Owner == owner && t.Name == name && t.RevokedAt == nil && t.ExpiresAt.After(now) {
			return store.APIToken{}, store.ErrAPITokenNameTaken
		}
	}
	t := Token{APIToken: store.APIToken{ID: int64(len(s.Tokens) + 1), Owner: owner, Name: name, CreatedAt: now,
		ExpiresAt: now.Add(lifetime)}, Hash: slices.Clone(hash)}
	s.Tokens = append(s.Tokens, t)
	return t.APIToken, nil
}

// APITokens implements graph.Store as store.APITokens does: every live
// token of owner, then at most endedLimit others, each part newest first.
func (s *Store) APITokens(_ context.Context, owner string, endedLimit int) ([]store.APIToken, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("APITokens"); err != nil {
		return nil, err
	}
	now := s.tokenNow()
	var live, ended []store.APIToken
	for i := len(s.Tokens) - 1; i >= 0; i-- {
		t := s.Tokens[i].APIToken
		switch {
		case t.Owner != owner:
		case t.RevokedAt == nil && t.ExpiresAt.After(now):
			live = append(live, t)
		case len(ended) < endedLimit:
			ended = append(ended, t)
		}
	}
	return append(live, ended...), nil
}

// RevokeAPIToken implements graph.Store as store.RevokeAPIToken does.
func (s *Store) RevokeAPIToken(_ context.Context, owner string, id int64) (store.APIToken, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("RevokeAPIToken"); err != nil {
		return store.APIToken{}, err
	}
	for i := range s.Tokens {
		t := &s.Tokens[i]
		if t.ID != id || t.Owner != owner {
			continue
		}
		if t.RevokedAt == nil {
			now := s.tokenNow()
			t.RevokedAt = &now
		}
		return t.APIToken, nil
	}
	return store.APIToken{}, store.ErrNoAPIToken
}

// AuthenticateAPIToken implements the web API's store as
// store.AuthenticateAPIToken does; a live token's last use is set to now
// when it is older than touchEvery.
func (s *Store) AuthenticateAPIToken(_ context.Context, hash []byte, touchEvery time.Duration) (store.APITokenAuth, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("AuthenticateAPIToken"); err != nil {
		return store.APITokenAuth{}, err
	}
	now := s.tokenNow()
	for i := range s.Tokens {
		t := &s.Tokens[i]
		if !bytes.Equal(t.Hash, hash) {
			continue
		}
		a := store.APITokenAuth{ID: t.ID, Owner: t.Owner, Hash: slices.Clone(t.Hash), Revoked: t.RevokedAt != nil,
			Expired: !t.ExpiresAt.After(now)}
		if !a.Revoked && !a.Expired && (t.LastUsedAt == nil || !t.LastUsedAt.After(now.Add(-touchEvery))) {
			t.LastUsedAt = &now
		}
		return a, nil
	}
	return store.APITokenAuth{}, store.ErrNoAPIToken
}
