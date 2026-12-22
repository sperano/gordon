package store

import (
	"context"
	"fmt"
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
// the text they stand for (tasks.search_text, from migration
// 202612220138_task_search_text, decodes them), in the order they are
// decoded: &amp; last, so
// "&amp;lt;" reads "&lt;". A no-break space reads as a space, the one
// typed.
var HTMLEntities = []struct{ Entity, Text string }{
	{"&nbsp;", " "}, {"&lt;", "<"}, {"&gt;", ">"}, {"&quot;", `"`}, {"&#39;", "'"}, {"&amp;", "&"},
}

// wordConditions is SQL holding when t's search_text (the title and the
// description's text, lowercased: migration 202612220138_task_search_text)
// contains each of words, read from the parameters numbered from first
// on: one LIKE per word, which the trigram index tasks_search_trgm serves
// when it exists. It returns the conditions and their arguments.
func wordConditions(words []string, first int) (string, []any) {
	conds := make([]string, len(words))
	args := make([]any, len(words))
	for i, w := range words {
		conds[i] = fmt.Sprintf(`t.search_text LIKE '%%' || lower($%d) || '%%'`, first+i)
		args[i] = escapeLike(w)
	}
	return strings.Join(conds, " AND "), args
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
	match := "false"
	args := []any{words, q.ID, q.Limit}
	if len(words) > 0 {
		var wordArgs []any
		match, wordArgs = wordConditions(words, len(args)+1)
		args = append(args, wordArgs...)
	}
	rows, err := s.pool.Query(ctx, `SELECT `+taskViewColumns+` FROM tasks t
		WHERE t.deleted_at IS NULL AND `+listedTask+` AND (t.id = $2 OR (`+match+`))
		ORDER BY t.id = $2 DESC,
			NOT EXISTS (SELECT 1 FROM unnest($1::text[]) w WHERE strpos(lower(t.title), lower(w)) = 0) DESC,
			t.updated_at DESC, t.id DESC
		LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TaskView, error) {
		return scanTaskView(r)
	})
}
