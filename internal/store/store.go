// Package store is Gordon's durable state in Postgres: the inbox of
// verified deliveries, the decisions taken on them, the ledger of handled
// requests and submitted runs, and the outbox of intended writes.
//
// Every worker claim takes a lease: a random token and an expiry. A write
// that completes a claimed row names the token, so a worker whose lease
// expired (and whose row another worker took) changes nothing: ErrLeaseLost.
// Lease expiry and backoff use the database clock, so pods with skewed
// clocks agree.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrLeaseLost refuses a write on a row whose lease this worker no longer
// holds: it expired and another claim took the row, or the row finished.
var ErrLeaseLost = errors.New("lease lost")

// Store is the Postgres store.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to url and checks the connection.
func Open(ctx context.Context, url string) (*Store, error) {
	s, err := Connect(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := s.pool.Ping(ctx); err != nil {
		s.pool.Close()
		return nil, fmt.Errorf("ping: %w", err)
	}
	return s, nil
}

// jitSetting is the server setting for just-in-time compilation, which
// Connect turns off on Gordon's sessions unless the URL sets it (a
// jit query parameter, which pgx sends as a startup setting). Gordon's
// reads are short, but their cost estimates are not: the board's
// (Tasks) is estimated at billions, well past jit_above_cost, so the
// server spent about a second compiling a read that runs in tens of
// milliseconds.
const jitSetting = "jit"

// Connect is Open without the ping: it connects on the first read, so a
// database down at start fails the reads, not the caller.
func Connect(ctx context.Context, url string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		// pgx's message can quote the URL, password included.
		return nil, errors.New("database url invalid")
	}
	if _, set := cfg.ConnConfig.RuntimeParams[jitSetting]; !set {
		cfg.ConnConfig.RuntimeParams[jitSetting] = "off"
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close releases the connections.
func (s *Store) Close() { s.pool.Close() }

// Ping checks the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }
