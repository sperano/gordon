package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// APIToken is a stored API token (api_tokens): never the token itself,
// only what the owner sees of it in the web app.
type APIToken struct {
	ID         int64
	Owner      string
	Name       string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// APITokenAuth is what an authentication by a token's digest finds: the
// token's id, owner and stored digest, and whether it still holds.
type APITokenAuth struct {
	ID      int64
	Owner   string
	Hash    []byte
	Revoked bool
	Expired bool
}

// ErrNoAPIToken reports a digest or an id no token of the owner has.
var ErrNoAPIToken = errors.New("no such API token")

// ErrAPITokenNameTaken refuses a mint whose name a live token of the
// owner already has.
var ErrAPITokenNameTaken = errors.New("a live API token already has this name")

// uniqueViolation is the SQLSTATE of a refused duplicate key.
const uniqueViolation = "23505"

// apiTokenColumns are the columns scanAPIToken reads, in its order.
const apiTokenColumns = "id, owner, name, created_at, expires_at, last_used_at, revoked_at"

func scanAPIToken(row pgx.Row) (APIToken, error) {
	var t APIToken
	err := row.Scan(&t.ID, &t.Owner, &t.Name, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt, &t.RevokedAt)
	return t, err
}

// MintAPIToken stores a new token of owner named name by its digest,
// expiring lifetime after the database's now; ErrAPITokenNameTaken when
// a live token of owner has the name.
func (s *Store) MintAPIToken(ctx context.Context, owner, name string, hash []byte, lifetime time.Duration) (APIToken, error) {
	t, err := scanAPIToken(s.pool.QueryRow(ctx, `INSERT INTO api_tokens (owner, name, token_hash, expires_at)
		VALUES ($1, $2, $3, now() + make_interval(secs => $4)) RETURNING `+apiTokenColumns,
		owner, name, hash, lifetime.Seconds()))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == "api_tokens_live_name" {
		return APIToken{}, ErrAPITokenNameTaken
	}
	if err != nil {
		return APIToken{}, fmt.Errorf("minting API token: %w", err)
	}
	return t, nil
}

// APITokens are owner's tokens: every live one (neither revoked nor
// expired by the database's clock) first, then at most endedLimit of the
// others; each part the newest first. A live token is never left out, so
// the owner can always revoke it, however many ended tokens are newer.
func (s *Store) APITokens(ctx context.Context, owner string, endedLimit int) ([]APIToken, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+apiTokenColumns+` FROM (
			SELECT `+apiTokenColumns+`, live, row_number() OVER (PARTITION BY live ORDER BY created_at DESC, id DESC) AS n
			FROM (SELECT `+apiTokenColumns+`, revoked_at IS NULL AND expires_at > now() AS live
				FROM api_tokens WHERE owner = $1) o
		) t
		WHERE live OR n <= $2
		ORDER BY live DESC, created_at DESC, id DESC`, owner, endedLimit)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (APIToken, error) { return scanAPIToken(r) })
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RevokeAPIToken revokes owner's token id at the database's now and
// returns it; a token revoked before is returned as it is (its first
// revocation stands). ErrNoAPIToken when owner has no token id.
func (s *Store) RevokeAPIToken(ctx context.Context, owner string, id int64) (APIToken, error) {
	t, err := scanAPIToken(s.pool.QueryRow(ctx, `UPDATE api_tokens SET revoked_at = now()
		WHERE id = $1 AND owner = $2 AND revoked_at IS NULL RETURNING `+apiTokenColumns, id, owner))
	if !errors.Is(err, pgx.ErrNoRows) {
		return t, err
	}
	t, err = scanAPIToken(s.pool.QueryRow(ctx, `SELECT `+apiTokenColumns+` FROM api_tokens
		WHERE id = $1 AND owner = $2`, id, owner))
	if errors.Is(err, pgx.ErrNoRows) {
		return APIToken{}, ErrNoAPIToken
	}
	return t, err
}

// AuthenticateAPIToken finds the token whose digest is hash, read fresh
// on every call (no cache: a revocation holds at the next request), and
// whether it is revoked or expired by the database's clock. A live token
// last used more than touchEvery ago (or never) has its last use moved
// to now in the same statement, so a busy token is written at most once
// per touchEvery, not once per request. ErrNoAPIToken for an unknown
// digest.
func (s *Store) AuthenticateAPIToken(ctx context.Context, hash []byte, touchEvery time.Duration) (APITokenAuth, error) {
	var a APITokenAuth
	err := s.pool.QueryRow(ctx, `WITH t AS (
			SELECT id, owner, token_hash, revoked_at IS NOT NULL AS revoked, expires_at <= now() AS expired
			FROM api_tokens WHERE token_hash = $1
		), touched AS (
			UPDATE api_tokens a SET last_used_at = now() FROM t
			WHERE a.id = t.id AND NOT t.revoked AND NOT t.expired
				AND (a.last_used_at IS NULL OR a.last_used_at <= now() - make_interval(secs => $2))
			RETURNING a.id
		)
		SELECT id, owner, token_hash, revoked, expired FROM t`, hash, touchEvery.Seconds()).
		Scan(&a.ID, &a.Owner, &a.Hash, &a.Revoked, &a.Expired)
	if errors.Is(err, pgx.ErrNoRows) {
		return APITokenAuth{}, ErrNoAPIToken
	}
	if err != nil {
		return APITokenAuth{}, fmt.Errorf("authenticating API token: %w", err)
	}
	return a, nil
}
