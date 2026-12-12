package graphtest

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// SearchTasks implements graph.Store: the views but the deleted ones
// holding every word in their title or description (an HTML one's tags
// left out), task q.ID first, then title matches, each group most
// recently changed first (then the highest id).
func (s *Store) SearchTasks(_ context.Context, q store.TaskSearch) ([]store.TaskView, error) {
	s.Lock()
	defer s.Unlock()
	if err := s.read("SearchTasks"); err != nil {
		return nil, err
	}
	out := []store.TaskView{}
	if len(q.Words) == 0 && q.ID == 0 {
		return out, nil
	}
	for _, v := range s.Views {
		if !v.Deleted && (v.ID == q.ID || (len(q.Words) > 0 && holdsAll(v.Row.Title+" "+searchDescription(v), q.Words))) {
			out = append(out, v)
		}
	}
	rank := func(v store.TaskView) int {
		switch {
		case v.ID == q.ID:
			return 0
		case holdsAll(v.Row.Title, q.Words):
			return 1
		}
		return 2
	}
	slices.SortFunc(out, func(a, b store.TaskView) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(b.ID, a.ID))
	})
	return out[:min(len(out), q.Limit)], nil
}

// htmlTag is a tag of an HTML description, which a search skips.
var htmlTag = regexp.MustCompile(`<[^>]*>`)

// searchDescription is the text of v's description a search reads: an
// HTML one's tags left out and its store.HTMLEntities decoded.
func searchDescription(v store.TaskView) string {
	if v.Description == nil {
		return ""
	}
	if v.DescriptionFormat == store.FormatMarkdown {
		return *v.Description
	}
	text := htmlTag.ReplaceAllString(*v.Description, " ")
	for _, e := range store.HTMLEntities {
		text = strings.ReplaceAll(text, e.Entity, e.Text)
	}
	return text
}

// holdsAll is whether text holds every word, case-insensitively.
func holdsAll(text string, words []string) bool {
	text = strings.ToLower(text)
	for _, w := range words {
		if !strings.Contains(text, strings.ToLower(w)) {
			return false
		}
	}
	return true
}
