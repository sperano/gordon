package store_test

import (
	"errors"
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
	want := []store.TaskTag{{"api", store.ColorPresets[0]}, {"web", store.ColorPresets[1]}}
	if got := tagsOf(t, web, first); !slices.Equal(got, want) {
		t.Fatalf("tags %v, want %v", got, want)
	}
	if changed, err := web.SetTaskTags(ctx, first, []string{"api", "WEB"}); err != nil || changed {
		t.Fatalf("same again = %v, %v; want no change", changed, err)
	}
	if _, err := web.SetTaskTags(ctx, second, []string{"web", "infra"}); err != nil {
		t.Fatal(err)
	}
	want = []store.TaskTag{{"infra", store.ColorPresets[2]}, {"web", store.ColorPresets[1]}}
	if got := tagsOf(t, web, second); !slices.Equal(got, want) {
		t.Fatalf("second's tags %v, want %v", got, want)
	}
	wantTags := []store.Tag{{"api", store.ColorPresets[0], 1}, {"infra", store.ColorPresets[2], 1},
		{"web", store.ColorPresets[1], 2}}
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
// and a missing one are refused, and nothing is written.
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
	if got := allTags(t, web); !slices.Equal(got, []store.Tag{{"web", store.ColorPresets[0], 1}}) {
		t.Fatalf("tags %v, want web on one task", got)
	}
	views, _, err := web.Tasks(ctx, store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		want := []store.TaskTag(nil)
		if v.ID == kept {
			want = []store.TaskTag{{"web", store.ColorPresets[0]}}
		}
		if !slices.Equal(v.Tags, want) {
			t.Errorf("listed task %d's tags %v, want %v", v.ID, v.Tags, want)
		}
	}
}

// TestUpdateTag: a rename carries the tag's tasks and a recolour shows
// on them; a clash, a missing tag and a bad edit are refused.
func TestUpdateTag(t *testing.T) {
	owner, web, _ := webStore(t)
	id := gordonID(t, owner, 101)
	if _, err := web.SetTaskTags(ctx, id, []string{"web", "api"}); err != nil {
		t.Fatal(err)
	}
	got, err := web.UpdateTag(ctx, "Web", store.TagEdit{Name: " Front End ", Color: "#123abc"})
	if err != nil || got != (store.Tag{Name: "front end", Color: "#123abc", Tasks: 1}) {
		t.Fatalf("update = %v, %v; want front end #123abc on one task", got, err)
	}
	want := []store.TaskTag{{"api", store.ColorPresets[0]}, {"front end", "#123abc"}}
	if tags := tagsOf(t, web, id); !slices.Equal(tags, want) {
		t.Fatalf("task's tags %v, want %v", tags, want)
	}
	cases := []struct {
		name string
		edit store.TagEdit
		err  error
	}{
		{"api", store.TagEdit{Name: "front end", Color: "#000000"}, store.ErrTagExists},
		{"web", store.TagEdit{Name: "web", Color: "#000000"}, store.ErrNoTag},
		{"", store.TagEdit{Name: "x", Color: "#000000"}, store.ErrNoTag},
		{"api", store.TagEdit{Name: "", Color: "#000000"}, store.ErrBadTag},
		{"api", store.TagEdit{Name: "api", Color: "violet"}, store.ErrBadTagColor},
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
	if tags := tagsOf(t, web, id); !slices.Equal(tags, []store.TaskTag{{"api", store.ColorPresets[0]}}) {
		t.Fatalf("task's tags %v, want api alone", tags)
	}
}

// TestTagChecks: the tables themselves refuse an uppercase or long name
// and a colour that is not a lowercase #rrggbb.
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
	} {
		var pgErr *pgconn.PgError
		if _, err := conn.Exec(ctx, q); !errors.As(err, &pgErr) || pgErr.Code != checkViolation {
			t.Errorf("%s = %v, want a check violation", q, err)
		}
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
	} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
}

func TestGrantNoOtherRoleTouchesTags(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	receiver, worker := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Receiver: receiver, Worker: worker}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{receiver, worker} {
		conn := roleConn(t, dbURL, r)
		for _, q := range []string{"SELECT name FROM tags", "SELECT tag FROM task_tags",
			"INSERT INTO tags (name, color) VALUES ('x', '#000000')"} {
			if _, err := conn.Exec(ctx, q); !denied(err) {
				t.Errorf("%s: %s = %v, want permission denied", r, q, err)
			}
		}
	}
}
