package store_test

import (
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// searchFixture gives tasks 101 to 106 the titles and descriptions the
// search tests read, each changed at its own minute.
func searchFixture(t *testing.T) (owner, web *store.Store, dbURL string) {
	t.Helper()
	owner, web, dbURL = webStore(t)
	for _, f := range []struct {
		id          int64
		title, desc string
		format      string
		minutes     int
	}{
		{101, "Search the tasks", "", "markdown", 1},
		{102, "Board columns", "a SEARCH box on the board", "markdown", 5},
		{103, "Search box", "", "markdown", 3},
		{104, "Tag soup", "<p><code>search</code> me</p>", "html", 4},
		{105, "Paragraphs", "<p>plain text R&amp;D&nbsp;budget &lt;draft&gt; &quot;q&quot; it&#39;s &amp;lt;kept</p>", "html", 6},
		{106, "Deleted search", "", "markdown", 7},
	} {
		storetest.Exec(t, dbURL, `UPDATE tasks SET title = $2, description = nullif($3, ''), description_format = $4
			WHERE id = $1`, f.id, f.title, f.desc, f.format)
		setTask(t, dbURL, f.id, store.StatusBacklog, "gordon", f.minutes)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET deleted_at = now() WHERE id = 106`)
	return owner, web, dbURL
}

func TestWebSearchTasksRanksTitleMatchesFirst(t *testing.T) {
	_, web, _ := searchFixture(t)
	views, err := web.SearchTasks(ctx, store.TaskSearch{Words: []string{"search"}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	// Titles 103 (minute 3) then 101 (1); descriptions 102 (5), then 104
	// (4, its text between tags); deleted 106 left out.
	if got, want := taskIDs(views), []int64{103, 101, 102, 104}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SearchTasks(search) = %v, want %v", got, want)
	}
}

func TestWebSearchTasksNeedsEveryWord(t *testing.T) {
	_, web, _ := searchFixture(t)
	views, err := web.SearchTasks(ctx, store.TaskSearch{Words: []string{"BOX", "search"}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := taskIDs(views), []int64{103, 102}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SearchTasks(BOX search) = %v, want %v", got, want)
	}
}

func TestWebSearchTasksSkipsHTMLTags(t *testing.T) {
	_, web, _ := searchFixture(t)
	for _, word := range []string{"code", "<p>"} {
		views, err := web.SearchTasks(ctx, store.TaskSearch{Words: []string{word}, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(views) != 0 {
			t.Errorf("SearchTasks(%q) = %v, want none: tags are not text", word, taskIDs(views))
		}
	}
}

func TestWebSearchTasksDecodesHTMLEntities(t *testing.T) {
	_, web, _ := searchFixture(t)
	for _, c := range []struct {
		word string
		want []int64
	}{
		{"r&d", []int64{105}},
		{"d budget", []int64{105}},
		{"<draft>", []int64{105}},
		{`"q"`, []int64{105}},
		{"it's", []int64{105}},
		{"&lt;kept", []int64{105}},
		{"&amp;", []int64{}},
		{"nbsp", []int64{}},
	} {
		views, err := web.SearchTasks(ctx, store.TaskSearch{Words: []string{c.word}, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if got := taskIDs(views); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SearchTasks(%q) = %v, want %v", c.word, got, c.want)
		}
	}
}

func TestWebSearchTasksKeepsMarkdownEntitiesLiteral(t *testing.T) {
	_, web, dbURL := searchFixture(t)
	storetest.Exec(t, dbURL, `UPDATE tasks SET description = 'R&amp;D' WHERE id = 103`)
	for _, c := range []struct {
		word string
		want []int64
	}{
		{"&amp;", []int64{103}},
		{"r&d", []int64{105}},
	} {
		views, err := web.SearchTasks(ctx, store.TaskSearch{Words: []string{c.word}, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if got := taskIDs(views); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SearchTasks(%q) = %v, want %v", c.word, got, c.want)
		}
	}
}

func TestWebSearchTasksPutsTheTypedIDFirst(t *testing.T) {
	owner, web, _ := searchFixture(t)
	id := gordonID(t, owner, 105)
	views, err := web.SearchTasks(ctx, store.TaskSearch{Words: []string{"search"}, ID: id, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := taskIDs(views), []int64{105, 103}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SearchTasks(search, id of 105, limit 2) = %v, want %v", got, want)
	}
	views, err = web.SearchTasks(ctx, store.TaskSearch{ID: id, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := taskIDs(views), []int64{105}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SearchTasks(id of 105) = %v, want %v", got, want)
	}
	deleted := gordonID(t, owner, 106)
	views, err = web.SearchTasks(ctx, store.TaskSearch{ID: deleted, Limit: 10})
	if err != nil || len(views) != 0 {
		t.Fatalf("SearchTasks(id of deleted 106) = %v, %v, want none", taskIDs(views), err)
	}
}

func TestWebSearchTasksIncludesClosedAndArchived(t *testing.T) {
	_, web, dbURL := searchFixture(t)
	setTask(t, dbURL, 101, store.StatusDone, "gordon", 1)
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = 103`)
	views, err := web.SearchTasks(ctx, store.TaskSearch{Words: []string{"search"}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := taskIDs(views), []int64{103, 101, 102, 104}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SearchTasks(search) = %v, want %v", got, want)
	}
	if !views[0].Archived || views[1].Row.Status != store.StatusDone {
		t.Fatalf("SearchTasks = %+v, want 103 archived and 101 done", views[:2])
	}
}

func TestWebSearchTasksWithoutWordsOrIDFindsNothing(t *testing.T) {
	_, web, _ := searchFixture(t)
	views, err := web.SearchTasks(ctx, store.TaskSearch{Limit: 10})
	if err != nil || views == nil || len(views) != 0 {
		t.Fatalf("SearchTasks() = %#v, %v, want an empty list", views, err)
	}
}

// TestWebSearchTasksMatchesLikeWildcardsLiterally: %, _ and backslash in
// a word are matched as typed, never as LIKE's wildcards or escape.
func TestWebSearchTasksMatchesLikeWildcardsLiterally(t *testing.T) {
	_, web, dbURL := searchFixture(t)
	storetest.Exec(t, dbURL, `UPDATE tasks SET description = 'cut 50% of a_b in C:\dir' WHERE id = 103`)
	for _, c := range []struct {
		word string
		want []int64
	}{
		{"50%", []int64{103}},
		{"a_b", []int64{103}},
		{`c:\dir`, []int64{103}},
		{"%", []int64{103}},
		{"_", []int64{103}},
		{"5_%", []int64{}},
		{"s%h", []int64{}},
		{`\d`, []int64{103}},
		{`\x`, []int64{}},
	} {
		views, err := web.SearchTasks(ctx, store.TaskSearch{Words: []string{c.word}, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if got := taskIDs(views); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SearchTasks(%q) = %v, want %v", c.word, got, c.want)
		}
	}
}
