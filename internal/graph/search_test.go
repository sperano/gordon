package graph_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// searchStore holds tasks 1 to 4: titles "Search box" (2) and "Search
// page" (1), a description match (3, changed last) and an unrelated task
// (4).
func searchStore() *graphtest.Store {
	desc := "<p>add a <b>search</b></p>"
	views := []store.TaskView{view(1, store.StatusDone, 1), view(2, store.StatusBacklog, 2),
		view(3, store.StatusReview, 9), view(4, store.StatusBacklog, 4)}
	views[0].Row.Title, views[1].Row.Title, views[2].Row.Title, views[3].Row.Title =
		"Search page", "Search box", "Header", "Board"
	views[2].Description = &desc
	return &graphtest.Store{Views: views}
}

func TestSearchTasksRanksTitleMatchesFirst(t *testing.T) {
	a := run(t, searchStore(), `{ searchTasks(query: "  SEARCH ") { id title status } }`)
	wantData(t, a, `{"searchTasks":[{"id":"2","title":"Search box","status":"BACKLOG"},
		{"id":"1","title":"Search page","status":"DONE"},{"id":"3","title":"Header","status":"REVIEW"}]}`)
}

func TestSearchTasksReadsHTMLEntitiesAsText(t *testing.T) {
	s := searchStore()
	desc := "<p>R&amp;D&nbsp;plan</p>"
	s.Views[3].Description = &desc
	wantData(t, run(t, s, `{ searchTasks(query: "r&d") { id } }`), `{"searchTasks":[{"id":"4"}]}`)
	wantData(t, run(t, s, `{ searchTasks(query: "amp") { id } }`), `{"searchTasks":[]}`)
}

func TestSearchTasksPutsATypedIDFirst(t *testing.T) {
	for _, query := range []string{"4", "#4"} {
		a := run(t, searchStore(), fmt.Sprintf(`{ searchTasks(query: %q) { id } }`, query))
		wantData(t, a, `{"searchTasks":[{"id":"4"}]}`)
	}
}

func TestSearchTasksHonoursLimit(t *testing.T) {
	a := run(t, searchStore(), `{ searchTasks(query: "search", limit: 1) { id } }`)
	wantData(t, a, `{"searchTasks":[{"id":"2"}]}`)
}

func TestSearchTasksDefaultLimit(t *testing.T) {
	s := &graphtest.Store{}
	for i := int64(1); i <= graph.DefaultSearchLimit+1; i++ {
		s.Views = append(s.Views, view(i, store.StatusBacklog, int(i)))
	}
	a := run(t, s, `{ searchTasks(query: "task") { id } }`)
	var got struct{ SearchTasks []struct{ ID string } }
	if err := json.Unmarshal(a.Data, &got); err != nil || len(a.Errors) > 0 {
		t.Fatalf("answer %s: %v %q", a.Data, err, a.messages())
	}
	if len(got.SearchTasks) != graph.DefaultSearchLimit || got.SearchTasks[0].ID != fmt.Sprint(graph.DefaultSearchLimit+1) {
		t.Fatalf("searchTasks = %+v, want the %d most recent", got.SearchTasks, graph.DefaultSearchLimit)
	}
}

func TestSearchTasksBlankFindsNothingWithoutReading(t *testing.T) {
	s := searchStore()
	a := run(t, s, `{ searchTasks(query: " \t ") { id } }`)
	wantData(t, a, `{"searchTasks":[]}`)
	if n := s.Reads["SearchTasks"]; n != 0 {
		t.Fatalf("SearchTasks read %d times, want 0", n)
	}
}

func TestSearchTasksRefusesBadArguments(t *testing.T) {
	long := strings.Repeat("a", graph.MaxSearchBytes+1)
	// Fewer runes than the bound, more bytes: the bound counts bytes.
	wide := strings.Repeat("é", graph.MaxSearchBytes/2+1)
	for _, c := range []struct{ query, want string }{
		{fmt.Sprintf(`{ searchTasks(query: %q) { id } }`, long), graph.ErrBadSearch.Error()},
		{fmt.Sprintf(`{ searchTasks(query: %q) { id } }`, wide), graph.ErrBadSearch.Error()},
		{`{ searchTasks(query: "a", limit: 0) { id } }`, graph.ErrBadSearchLimit.Error()},
		{fmt.Sprintf(`{ searchTasks(query: "a", limit: %d) { id } }`, graph.MaxSearchLimit+1), graph.ErrBadSearchLimit.Error()},
	} {
		s := searchStore()
		wantError(t, run(t, s, c.query), c.want, `null`)
		if n := s.Reads["SearchTasks"]; n != 0 {
			t.Errorf("%s: SearchTasks read %d times, want 0", c.query, n)
		}
	}
	at := strings.Repeat("a", graph.MaxSearchBytes)
	wantData(t, run(t, searchStore(), fmt.Sprintf(`{ searchTasks(query: %q) { id } }`, at)), `{"searchTasks":[]}`)
}

func TestSearchTasksPassesAStoreFailure(t *testing.T) {
	s := searchStore()
	s.Fail = map[string]error{"SearchTasks": errors.New("store down")}
	wantError(t, run(t, s, `{ searchTasks(query: "search") { id } }`), "store down", `null`)
}

func TestSearchOf(t *testing.T) {
	for _, c := range []struct {
		query string
		want  store.TaskSearch
	}{
		{"", store.TaskSearch{Words: []string{}}},
		{" search  box ", store.TaskSearch{Words: []string{"search", "box"}}},
		{"12", store.TaskSearch{Words: []string{"12"}, ID: 12}},
		{" #12 ", store.TaskSearch{Words: []string{"12"}, ID: 12}},
		{"#12 box", store.TaskSearch{Words: []string{"#12", "box"}}},
		{"012", store.TaskSearch{Words: []string{"012"}}},
		{"#", store.TaskSearch{Words: []string{"#"}}},
		{"999999999999999999", store.TaskSearch{Words: []string{"999999999999999999"}, ID: 999999999999999999}},
	} {
		if got := graph.SearchOf(c.query); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SearchOf(%q) = %+v, want %+v", c.query, got, c.want)
		}
	}
}

func TestSearchRows(t *testing.T) {
	ptr := func(n int) *int { return &n }
	for _, c := range []struct {
		limit *int
		want  int
	}{{nil, graph.DefaultSearchLimit}, {ptr(7), 7}, {ptr(0), 1}, {ptr(graph.MaxSearchLimit + 1), graph.MaxSearchLimit}} {
		if got := graph.SearchRows(c.limit); got != c.want {
			t.Errorf("SearchRows(%v) = %d, want %d", c.limit, got, c.want)
		}
	}
	cfg := graph.NewConfig(&graph.Resolver{Routing: testRouting()})
	if got := cfg.Complexity.Query.SearchTasks(3, "a", ptr(7)); got != 1+3+7 {
		t.Errorf("searchTasks complexity = %d, want 11", got)
	}
}
