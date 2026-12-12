package store

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/run"
)

// MaxRunIdentities is the most names one RunIdentities call looks up:
// the pods page asks for the runs of one namespace's live pods.
const MaxRunIdentities = 500

// RunIdentities are the stored identities of the runs named names, by
// name; a name the store does not have is absent. Past
// MaxRunIdentities names it looks up only the first ones. It reads only
// runs' name and identity, which the web role may.
func (s *Store) RunIdentities(ctx context.Context, names []string) (map[string]run.Identity, error) {
	if len(names) > MaxRunIdentities {
		names = names[:MaxRunIdentities]
	}
	out := map[string]run.Identity{}
	if len(names) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT name, identity FROM runs WHERE name = ANY($1)`, names)
	if err != nil {
		return nil, err
	}
	var name string
	var id run.Identity
	_, err = pgx.ForEachRow(rows, []any{&name, &id}, func() error {
		out[name] = id
		id = run.Identity{}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
