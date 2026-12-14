package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// BuilderProbe is a BuildKit builder's latest probe (builder_probes).
type BuilderProbe struct {
	// Platform is the builder's platform (linux/amd64); Address its
	// tcp://host:port.
	Platform, Address string
	// State is healthy, unreachable or refused.
	State   string
	Workers int
	// Error is the probe's error; empty when healthy.
	Error string
	// CheckedAt is when the probe started; Since when State began.
	CheckedAt, Since time.Time
}

// BuilderProbeChange is a builder whose state a recorded probe changed.
type BuilderProbeChange struct {
	// Previous is the state before the probe; empty on the platform's
	// first probe.
	Previous string
	Probe    BuilderProbe
}

// builderProbesLock serializes the replicas' rounds.
const builderProbesLock = "gordon/builder-probes"

// RecordBuilderProbes replaces each probe's platform's row with it and
// deletes the rows of the platforms not probed (no longer configured), in
// one transaction. A probe keeps its row's Since while its state holds and
// starts it at CheckedAt otherwise (the probe's own Since is ignored); a
// probe older than its row (a slower replica's) is dropped. It returns the
// changes of state, by platform. No probes clears the table.
func (s *Store) RecordBuilderProbes(ctx context.Context, probes []BuilderProbe) ([]BuilderProbeChange, error) {
	var changes []BuilderProbeChange
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", builderProbesLock); err != nil {
			return err
		}
		prev, err := builderProbesForUpdate(ctx, tx)
		if err != nil {
			return err
		}
		sorted := slices.SortedFunc(slices.Values(probes), func(a, b BuilderProbe) int {
			return strings.Compare(a.Platform, b.Platform)
		})
		platforms := make([]string, 0, len(sorted))
		for _, p := range sorted {
			platforms = append(platforms, p.Platform)
			c, write := nextBuilderProbe(prev, p)
			if !write {
				continue
			}
			if err := upsertBuilderProbe(ctx, tx, c.Probe); err != nil {
				return err
			}
			if c.Previous != c.Probe.State {
				changes = append(changes, c)
			}
		}
		_, err = tx.Exec(ctx, `DELETE FROM builder_probes WHERE NOT (platform = ANY($1))`, platforms)
		return err
	})
	return changes, err
}

// nextBuilderProbe is p as recorded over its platform's row in prev, with
// its previous state; false for a probe older than the row.
func nextBuilderProbe(prev map[string]BuilderProbe, p BuilderProbe) (BuilderProbeChange, bool) {
	old, known := prev[p.Platform]
	if known && old.CheckedAt.After(p.CheckedAt) {
		return BuilderProbeChange{}, false
	}
	p.Since = p.CheckedAt
	if known && old.State == p.State {
		p.Since = old.Since
	}
	return BuilderProbeChange{Previous: old.State, Probe: p}, true
}

func builderProbesForUpdate(ctx context.Context, tx pgx.Tx) (map[string]BuilderProbe, error) {
	rows, err := tx.Query(ctx, `SELECT `+builderProbeColumns+` FROM builder_probes FOR UPDATE`)
	if err != nil {
		return nil, err
	}
	list, err := collectBuilderProbes(rows)
	if err != nil {
		return nil, err
	}
	out := make(map[string]BuilderProbe, len(list))
	for _, p := range list {
		out[p.Platform] = p
	}
	return out, nil
}

func upsertBuilderProbe(ctx context.Context, tx pgx.Tx, p BuilderProbe) error {
	_, err := tx.Exec(ctx, `INSERT INTO builder_probes (`+builderProbeColumns+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (platform) DO UPDATE SET address = EXCLUDED.address, state = EXCLUDED.state,
			workers = EXCLUDED.workers, error = EXCLUDED.error, checked_at = EXCLUDED.checked_at,
			since = EXCLUDED.since`,
		p.Platform, p.Address, p.State, p.Workers, p.Error, p.CheckedAt, p.Since)
	return err
}

// builderProbeColumns are builder_probes' columns, in BuilderProbe's
// scan order.
const builderProbeColumns = "platform, address, state, workers, error, checked_at, since"

// BuilderProbes are the builders' latest probes, by platform.
func (s *Store) BuilderProbes(ctx context.Context) ([]BuilderProbe, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+builderProbeColumns+` FROM builder_probes ORDER BY platform`)
	if err != nil {
		return nil, err
	}
	return collectBuilderProbes(rows)
}

func collectBuilderProbes(rows pgx.Rows) ([]BuilderProbe, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (BuilderProbe, error) {
		var p BuilderProbe
		err := r.Scan(&p.Platform, &p.Address, &p.State, &p.Workers, &p.Error, &p.CheckedAt, &p.Since)
		p.CheckedAt, p.Since = p.CheckedAt.UTC(), p.Since.UTC()
		return p, err
	})
}
