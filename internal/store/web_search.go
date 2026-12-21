package store

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// TaskSearch selects the tasks SearchTasks finds: those whose title or
// description holds every word (case-insensitively), and task ID.
type TaskSearch struct {
	// Words are what a match holds, each anywhere in its title or its
	// description's text (an HTML description's tags left out).
	Words []string
	// ID is a Gordon id typed as the query; 0 when none was.
	ID    int64
	Limit int
}

// HTMLEntities are the entities of an HTML description a search reads as
// the text they stand for, in the order they are decoded: &amp; last, so
// "&amp;lt;" reads "&lt;". A no-break space reads as a space, the one
// typed.
var HTMLEntities = []struct{ Entity, Text string }{
	{"&nbsp;", " "}, {"&lt;", "<"}, {"&gt;", ">"}, {"&quot;", `"`}, {"&#39;", "'"}, {"&amp;", "&"},
}

// searchText is SQL for the text of task t a word is looked for in: its
// title and its description, the tags of an HTML one stripped, then its
// HTMLEntities decoded.
var searchText = `lower(t.title || ' ' || CASE WHEN t.description_format = 'html'
	THEN ` + decodeEntities(`regexp_replace(coalesce(t.description, ''), '<[^>]*>', ' ', 'g')`) + `
	ELSE coalesce(t.description, '') END)`

// decodeEntities is SQL decoding HTMLEntities in the text of SQL expr.
func decodeEntities(expr string) string {
	for _, e := range HTMLEntities {
		expr = "replace(" + expr + ", " + sqlString(e.Entity) + ", " + sqlString(e.Text) + ")"
	}
	return expr
}

// sqlString is s as an SQL string literal.
func sqlString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// SearchTasks reads up to q.Limit tasks q finds, but the deleted ones
// and internal orchestration tasks, archived and closed tasks included: task q.ID
// first, then the tasks whose title holds every word, then the others,
// each group most recently changed first (then the highest id). No word
// and no id finds nothing.
func (s *Store) SearchTasks(ctx context.Context, q TaskSearch) ([]TaskView, error) {
	if len(q.Words) == 0 && q.ID == 0 {
		return []TaskView{}, nil
	}
	words := q.Words
	if words == nil {
		words = []string{}
	}
	rows, err := s.pool.Query(ctx, `SELECT `+taskViewColumns+` FROM tasks t
		WHERE t.deleted_at IS NULL AND `+listedTask+` AND (t.id = $2 OR (cardinality($1::text[]) > 0 AND NOT EXISTS (
			SELECT 1 FROM unnest($1::text[]) w WHERE strpos(`+searchText+`, lower(w)) = 0)))
		ORDER BY t.id = $2 DESC,
			NOT EXISTS (SELECT 1 FROM unnest($1::text[]) w WHERE strpos(lower(t.title), lower(w)) = 0) DESC,
			t.updated_at DESC, t.id DESC
		LIMIT $3`, words, q.ID, q.Limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TaskView, error) {
		return scanTaskView(r)
	})
}
