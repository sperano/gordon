package graph

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

const (
	// MaxSearchBytes bounds a searchTasks query.
	MaxSearchBytes = 200
	// MaxSearchLimit is the most tasks a search answers.
	MaxSearchLimit = 200
	// DefaultSearchLimit is the schema's default limit, for a caller
	// passing null.
	DefaultSearchLimit = 50
)

// ErrBadSearch refuses a query longer than MaxSearchBytes.
var ErrBadSearch = fmt.Errorf("query must be at most %d bytes", MaxSearchBytes)

// ErrBadSearchLimit refuses a limit outside 1 to MaxSearchLimit.
var ErrBadSearchLimit = fmt.Errorf("limit must be an integer from 1 to %d", MaxSearchLimit)

// typedTaskID is a query naming a Gordon id: 12 or #12.
var typedTaskID = regexp.MustCompile(`^#?([1-9][0-9]{0,17})$`)

// searchTasks answers searchTasks (the schema says what it finds).
func (r *Resolver) searchTasks(ctx context.Context, query string, limit *int) ([]TaskSummary, error) {
	if len(query) > MaxSearchBytes {
		return nil, ErrBadSearch
	}
	n := DefaultSearchLimit
	if limit != nil {
		n = *limit
	}
	if n < 1 || n > MaxSearchLimit {
		return nil, ErrBadSearchLimit
	}
	q := SearchOf(query)
	out := []TaskSummary{}
	if len(q.Words) == 0 {
		return out, nil
	}
	q.Limit = n
	views, err := r.Store.SearchTasks(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, v := range views {
		s, err := Summary(v)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// SearchOf is the store's search of query: its words, and the Gordon id
// it names when it is one (the word then its digits, without #).
func SearchOf(query string) store.TaskSearch {
	words := strings.Fields(query)
	if len(words) != 1 {
		return store.TaskSearch{Words: words}
	}
	m := typedTaskID.FindStringSubmatch(words[0])
	if m == nil {
		return store.TaskSearch{Words: words}
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return store.TaskSearch{Words: words}
	}
	return store.TaskSearch{Words: []string{m[1]}, ID: id}
}

// SearchRows is the most rows a search of limit reads, as weighed: the
// default for nil, capped to 1 to MaxSearchLimit (the resolver refuses a
// limit outside, with its own error rather than the bound's).
func SearchRows(limit *int) int {
	n := DefaultSearchLimit
	if limit != nil {
		n = *limit
	}
	return min(max(n, 1), MaxSearchLimit)
}
