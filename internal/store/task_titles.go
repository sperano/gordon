package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// MaxTaskTitles is the most ids one TaskTitles call looks up: the pods
// page asks for the tasks of one namespace's live runs.
const MaxTaskTitles = 500

// TaskTitles are the titles of the tasks ids (Gordon ids), by id; an id
// the store does not have is absent. Past MaxTaskTitles ids it looks up
// only the first ones. It reads only tasks' id and title, which the web
// role may.
func (s *Store) TaskTitles(ctx context.Context, ids []int64) (map[int64]string, error) {
	if len(ids) > MaxTaskTitles {
		ids = ids[:MaxTaskTitles]
	}
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT id, title FROM tasks WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	var id int64
	var title string
	_, err = pgx.ForEachRow(rows, []any{&id, &title}, func() error {
		out[id] = title
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
