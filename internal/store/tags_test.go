package store_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func TestNormalizeTag(t *testing.T) {
	long := strings.Repeat("é", store.MaxTagLength)
	cases := []struct {
		in, want string
		err      error
	}{
		{"web", "web", nil},
		{"  Web \t  UI ", "web ui", nil},
		{"Été", "été", nil},
		{long, long, nil},
		{long + "x", "", store.ErrBadTag},
		{"", "", store.ErrBadTag},
		{"   ", "", store.ErrBadTag},
		{"a,b", "", store.ErrBadTag},
		{"a\x07b", "", store.ErrBadTag},
	}
	for _, c := range cases {
		got, err := store.NormalizeTag(c.in)
		if got != c.want || !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("NormalizeTag(%q) = %q, %v; want %q, %v", c.in, got, err, c.want, c.err)
		}
	}
}

func TestValidTagColor(t *testing.T) {
	for c, want := range map[string]bool{"#0a1b2c": true, "#0A1B2C": false, "0a1b2c": false, "#0a1b2": false,
		"violet": false, "": false} {
		if got := store.ValidTagColor(c); got != want {
			t.Errorf("ValidTagColor(%q) = %v, want %v", c, got, want)
		}
	}
}

// tagsOf reads Gordon task id's tags through TaskView.
func tagsOf(t *testing.T, s *store.Store, id int64) []store.TaskTag {
	t.Helper()
	v, err := s.TaskView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return v.Tags
}

// allTags reads every tag.
func allTags(t *testing.T, s *store.Store) []store.Tag {
	t.Helper()
	tags, err := s.Tags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return tags
}

// TestSetTaskTags: the web role tags a task, creating each new tag in
// the next preset colour (by name), and an existing tag keeps its
// colour on another task; setting the same tags changes nothing, and
// none clears them.
func TestSetTaskTags(t *testing.T) {
	owner, web, _ := webStore(t)
	first, second := gordonID(t, owner, 101), gordonID(t, owner, 102)
	if got := tagsOf(t, web, first); got != nil {
		t.Fatalf("new task's tags %v, want none", got)
	}
	changed, err := web.SetTaskTags(ctx, first, []string{"Web", "api", "web"})
	if err != nil || !changed {
		t.Fatalf("set = %v, %v; want a change", changed, err)
	}
	want := []store.TaskTag{{Name: "api", Color: store.ColorPresets[0]}, {Name: "web", Color: store.ColorPresets[1]}}
	if got := tagsOf(t, web, first); !slices.Equal(got, want) {
		t.Fatalf("tags %v, want %v", got, want)
	}
	if changed, err := web.SetTaskTags(ctx, first, []string{"api", "WEB"}); err != nil || changed {
		t.Fatalf("same again = %v, %v; want no change", changed, err)
	}
	if _, err := web.SetTaskTags(ctx, second, []string{"web", "infra"}); err != nil {
		t.Fatal(err)
	}
	want = []store.TaskTag{{Name: "infra", Color: store.ColorPresets[2]}, {Name: "web", Color: store.ColorPresets[1]}}
	if got := tagsOf(t, web, second); !slices.Equal(got, want) {
		t.Fatalf("second's tags %v, want %v", got, want)
	}
	wantTags := []store.Tag{{Name: "api", Color: store.ColorPresets[0], Tasks: 1}, {Name: "infra", Color: store.ColorPresets[2], Tasks: 1},
		{Name: "web", Color: store.ColorPresets[1], Tasks: 2}}
	if got := allTags(t, web); !slices.Equal(got, wantTags) {
		t.Fatalf("tags %v, want %v", got, wantTags)
	}
	if changed, err := web.SetTaskTags(ctx, first, nil); err != nil || !changed {
		t.Fatalf("clear = %v, %v; want a change", changed, err)
	}
	if got := tagsOf(t, web, first); got != nil {
		t.Fatalf("cleared tags %v, want none", got)
	}
	wantTags[0].Tasks, wantTags[2].Tasks = 0, 1
	if got := allTags(t, web); !slices.Equal(got, wantTags) {
		t.Fatalf("tags after clearing %v, want %v (a tag outlives its last task)", got, wantTags)
	}
}

// TestSetTaskTagsMarksTheTaskChanged: a change of tags moves the task's
// updated_at; no change leaves it.
func TestSetTaskTagsMarksTheTaskChanged(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 103)
	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	storetest.Exec(t, dbURL, `UPDATE tasks SET updated_at = $2 WHERE id = $1`, id, old)
	updated := func() time.Time {
		var at time.Time
		storetest.QueryRow(t, dbURL, `SELECT updated_at FROM tasks WHERE id = $1`, []any{id}, &at)
		return at
	}
	if _, err := web.SetTaskTags(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	if got := updated(); !got.Equal(old) {
		t.Fatalf("no change: updated_at %v, want %v", got, old)
	}
	if _, err := web.SetTaskTags(ctx, id, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	if got := updated(); !got.After(old) {
		t.Fatalf("a change: updated_at %v, want after %v", got, old)
	}
}

// TestSetTaskTagsRefusals: a bad name, too many tags, an archived task
// and a missing one are refused, and nothing is written; the most tags
// are taken, duplicates not counted.
func TestSetTaskTagsRefusals(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id := gordonID(t, owner, 104)
	tooMany := make([]string, store.MaxTaskTags+1)
	for i := range tooMany {
		tooMany[i] = string(rune('a' + i))
	}
	if _, err := web.SetTaskTags(ctx, id, []string{"ok", "a,b"}); !errors.Is(err, store.ErrBadTag) {
		t.Fatalf("bad name: %v, want ErrBadTag", err)
	}
	if _, err := web.SetTaskTags(ctx, id, tooMany); !errors.Is(err, store.ErrTooManyTags) {
		t.Fatalf("too many: %v, want ErrTooManyTags", err)
	}
	if _, err := web.SetTaskTags(ctx, id, tooMany[:store.MaxTaskTags]); err != nil {
		t.Fatalf("the most: %v", err)
	}
	// Duplicates are dropped before the count: one more name, but no new tag.
	if _, err := web.SetTaskTags(ctx, id, append(tooMany[:store.MaxTaskTags:store.MaxTaskTags], "A")); err != nil {
		t.Fatalf("the most with a duplicate: %v", err)
	}
	if _, err := web.SetTaskTags(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET archived_at = now() WHERE id = $1`, id)
	if _, err := web.SetTaskTags(ctx, id, []string{"web"}); !errors.Is(err, store.ErrTaskArchived) {
		t.Fatalf("archived: %v, want ErrTaskArchived", err)
	}
	if got := tagsOf(t, owner, id); got != nil {
		t.Fatalf("refused task's tags %v, want none", got)
	}
	if _, err := web.SetTaskTags(ctx, 999999, []string{"web"}); !errors.Is(err, store.ErrNoTask) {
		t.Fatalf("no task: %v, want ErrNoTask", err)
	}
	for _, g := range allTags(t, web) {
		if g.Name == "web" || g.Name == "ok" {
			t.Errorf("a refused write created tag %q", g.Name)
		}
	}
}

// TestTagsListLeavesOutDeletedTasks: a deleted task does not count
// toward its tags, and the task lists read the tags.
func TestTagsListLeavesOutDeletedTasks(t *testing.T) {
	owner, web, dbURL := webStore(t)
	kept, deleted := gordonID(t, owner, 105), gordonID(t, owner, 106)
	for _, id := range []int64{kept, deleted} {
		if _, err := web.SetTaskTags(ctx, id, []string{"web"}); err != nil {
			t.Fatal(err)
		}
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET deleted_at = now() WHERE id = $1`, deleted)
	if got := allTags(t, web); !slices.Equal(got, []store.Tag{{Name: "web", Color: store.ColorPresets[0], Tasks: 1}}) {
		t.Fatalf("tags %v, want web on one task", got)
	}
	views, _, err := web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, v := range views {
		want := []store.TaskTag(nil)
		if v.ID == kept {
			listed, want = true, []store.TaskTag{{Name: "web", Color: store.ColorPresets[0]}}
		}
		if !slices.Equal(v.Tags, want) {
			t.Errorf("listed task %d's tags %v, want %v", v.ID, v.Tags, want)
		}
	}
	if !listed {
		t.Fatalf("kept task %d not listed in %v", kept, views)
	}
}

// color is c as TagEdit takes it.
func color(c string) *string { return &c }

// TestUpdateTag: a rename carries the tag's tasks and a recolour shows
// on them, a rename with no colour keeps the tag's, the answer counts no
// deleted task; a clash, a missing tag and a bad edit are refused.
func TestUpdateTag(t *testing.T) {
	owner, web, dbURL := webStore(t)
	id, deleted := gordonID(t, owner, 101), gordonID(t, owner, 102)
	if _, err := web.SetTaskTags(ctx, id, []string{"web", "api"}); err != nil {
		t.Fatal(err)
	}
	if _, err := web.SetTaskTags(ctx, deleted, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `UPDATE tasks SET deleted_at = now() WHERE id = $1`, deleted)
	got, err := web.UpdateTag(ctx, "Web", store.TagEdit{Name: " Front End ", Color: color("#123abc")})
	if err != nil || got != (store.Tag{Name: "front end", Color: "#123abc", Tasks: 1}) {
		t.Fatalf("update = %v, %v; want front end #123abc on one task", got, err)
	}
	got, err = web.UpdateTag(ctx, "front end", store.TagEdit{Name: "ui"})
	if err != nil || got != (store.Tag{Name: "ui", Color: "#123abc", Tasks: 1}) {
		t.Fatalf("rename with no colour = %v, %v; want ui keeping #123abc", got, err)
	}
	want := []store.TaskTag{{Name: "api", Color: store.ColorPresets[0]}, {Name: "ui", Color: "#123abc"}}
	if tags := tagsOf(t, web, id); !slices.Equal(tags, want) {
		t.Fatalf("task's tags %v, want %v", tags, want)
	}
	cases := []struct {
		name string
		edit store.TagEdit
		err  error
	}{
		{"api", store.TagEdit{Name: "ui", Color: color("#000000")}, store.ErrTagExists},
		{"web", store.TagEdit{Name: "web", Color: color("#000000")}, store.ErrNoTag},
		{"web", store.TagEdit{Name: "web"}, store.ErrNoTag},
		{"", store.TagEdit{Name: "x", Color: color("#000000")}, store.ErrNoTag},
		{"api", store.TagEdit{Name: "", Color: color("#000000")}, store.ErrBadTag},
		{"api", store.TagEdit{Name: "api", Color: color("violet")}, store.ErrBadTagColor},
	}
	for _, c := range cases {
		if _, err := web.UpdateTag(ctx, c.name, c.edit); !errors.Is(err, c.err) {
			t.Errorf("update %q to %v: %v, want %v", c.name, c.edit, err, c.err)
		}
	}
	if tags := tagsOf(t, web, id); !slices.Equal(tags, want) {
		t.Fatalf("task's tags after refusals %v, want %v", tags, want)
	}
}

// TestDeleteTag: deleting a tag takes it off its tasks; a second delete
// and a bad name find none.
func TestDeleteTag(t *testing.T) {
	owner, web, _ := webStore(t)
	id := gordonID(t, owner, 101)
	if _, err := web.SetTaskTags(ctx, id, []string{"web", "api"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		want bool
	}{{"WEB", true}, {"web", false}, {",", false}} {
		if got, err := web.DeleteTag(ctx, c.name); err != nil || got != c.want {
			t.Errorf("delete %q = %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	if tags := tagsOf(t, web, id); !slices.Equal(tags, []store.TaskTag{{Name: "api", Color: store.ColorPresets[0]}}) {
		t.Fatalf("task's tags %v, want api alone", tags)
	}
}

// TestTagChecks: the tables themselves refuse a name NormalizeTag would
// not give (uppercase, blank, long, untrimmed, with a run of white
// space, a tab, a comma or a control character) and a colour that is
// not a lowercase #rrggbb, and take a normalized one.
func TestTagChecks(t *testing.T) {
	_, dbURL := storetest.Open(t)
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, q := range []string{
		`INSERT INTO tags (name, color) VALUES ('Web', '#000000')`,
		`INSERT INTO tags (name, color) VALUES ('', '#000000')`,
		`INSERT INTO tags (name, color) VALUES ('` + strings.Repeat("a", store.MaxTagLength+1) + `', '#000000')`,
		`INSERT INTO tags (name, color) VALUES ('web', 'violet')`,
		`INSERT INTO tags (name, color) VALUES ('web', '#ABCDEF')`,
		`INSERT INTO tags (name, color) VALUES (' web', '#000000')`,
		`INSERT INTO tags (name, color) VALUES ('web ', '#000000')`,
		`INSERT INTO tags (name, color) VALUES ('web  ui', '#000000')`,
		`INSERT INTO tags (name, color) VALUES (E'web\tui', '#000000')`,
		`INSERT INTO tags (name, color) VALUES ('a,b', '#000000')`,
		`INSERT INTO tags (name, color) VALUES ('a' || chr(7) || 'b', '#000000')`,
	} {
		var pgErr *pgconn.PgError
		if _, err := conn.Exec(ctx, q); !errors.As(err, &pgErr) || pgErr.Code != checkViolation {
			t.Errorf("%s = %v, want a check violation", q, err)
		}
	}
	if _, err := conn.Exec(ctx, `INSERT INTO tags (name, color) VALUES ('web ui été', '#000000')`); err != nil {
		t.Fatalf("a normalized name: %v", err)
	}
}

func TestGrantWebTagRightsAreExact(t *testing.T) {
	owner, web, dbURL, name := webRole(t)
	if _, err := web.SetTaskTags(ctx, gordonID(t, owner, 101), []string{"web"}); err != nil {
		t.Fatal(err)
	}
	conn := roleConn(t, dbURL, name)
	for _, q := range []string{
		"UPDATE tags SET created_at = now()",
		"UPDATE task_tags SET tag = 'web'",
		"TRUNCATE tags",
		"TRUNCATE task_tags",
		"INSERT INTO tags (name, color, created_at) VALUES ('x', '#000000', now())",
		"SELECT created_at FROM tags",
		"SELECT created_at FROM task_tags",
	} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
}

// TestGrantWorkerOnlyReadsTags: the worker reads the tags' names and
// colours (its MCP server's task search reads a task's), never their
// creation times, and writes none; the receiver
// touches neither table.
func TestGrantWorkerOnlyReadsTags(t *testing.T) {
	owner, web, dbURL, webName := webRole(t)
	id := gordonID(t, owner, 101)
	if _, err := web.SetTaskTags(ctx, id, []string{"web"}); err != nil {
		t.Fatal(err)
	}
	receiver, worker := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Receiver: receiver, Worker: worker, Web: webName}); err != nil {
		t.Fatal(err)
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, worker, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ws.Close)
	views, err := ws.SearchTasks(ctx, store.TaskSearch{ID: id, Limit: 1})
	want := []store.TaskTag{{Name: "web", Color: store.ColorPresets[0]}}
	if err != nil || len(views) != 1 || !slices.Equal(views[0].Tags, want) {
		t.Fatalf("worker's search = %v, %v; want task %d tagged %v", views, err, id, want)
	}
	writes := []string{"INSERT INTO tags (name, color) VALUES ('x', '#000000')", "UPDATE tags SET color = '#000000'",
		"DELETE FROM tags", "INSERT INTO task_tags (task_id, tag) VALUES (1, 'web')", "DELETE FROM task_tags"}
	deniedAs(t, dbURL, worker, append(writes, "SELECT created_at FROM tags", "SELECT created_at FROM task_tags")...)
	deniedAs(t, dbURL, receiver, append(writes, "SELECT name FROM tags", "SELECT tag FROM task_tags")...)
}

// TestTagsReadsAtMostTheLimit: Tags reads the first MaxListedTags by
// name, and a tag past them is still updated and answered.
func TestTagsReadsAtMostTheLimit(t *testing.T) {
	_, web, dbURL := webStore(t)
	storetest.Exec(t, dbURL, `INSERT INTO tags (name, color)
		SELECT 'tag ' || lpad(i::text, 4, '0'), '#000000' FROM generate_series(1, $1::int) AS i`, store.MaxListedTags+1)
	tags := allTags(t, web)
	if len(tags) != store.MaxListedTags || tags[0].Name != "tag 0001" ||
		tags[len(tags)-1].Name != fmt.Sprintf("tag %04d", store.MaxListedTags) {
		t.Fatalf("%d tags from %v to %v; want the first %d", len(tags), tags[0], tags[len(tags)-1], store.MaxListedTags)
	}
	last := fmt.Sprintf("tag %04d", store.MaxListedTags+1)
	got, err := web.UpdateTag(ctx, last, store.TagEdit{Name: last, Color: color("#123abc")})
	if want := (store.Tag{Name: last, Color: "#123abc"}); err != nil || got != want {
		t.Fatalf("update past the limit = %v, %v; want %v", got, err, want)
	}
}
