package store_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// marker is who sets the marks in these tests.
const marker = "eric"

// markStore is webStore with tasks in the projects alpha, beta, gamma,
// delta and gordon.
func markStore(t *testing.T) (owner, web *store.Store, dbURL string) {
	t.Helper()
	owner, web, dbURL = webStore(t)
	for id, p := range map[int64]string{101: "gamma", 102: "alpha", 103: "delta", 104: "beta"} {
		setTask(t, dbURL, id, store.StatusBacklog, p, 0)
	}
	return owner, web, dbURL
}

func mark(t *testing.T, s *store.Store, project string, kind store.MarkKind, on bool) store.ProjectMark {
	t.Helper()
	m, err := s.MarkProject(ctx, project, kind, on, marker, nil)
	if err != nil {
		t.Fatalf("MarkProject(%s, %s, %v) = %v", project, kind, on, err)
	}
	return m
}

func TestProjectMarksListFavoritesFirstAndArchivedLast(t *testing.T) {
	owner, web, _ := markStore(t)
	seed := gordonSettings()
	seed.Color = "blue"
	if _, err := owner.SeedProjectSettings(ctx, []store.ProjectSettings{seed}); err != nil {
		t.Fatal(err)
	}
	mark(t, web, "gordon", store.MarkFavorite, true)
	mark(t, web, "delta", store.MarkFavorite, true)
	mark(t, web, "alpha", store.MarkArchived, true)
	mark(t, web, "beta", store.MarkFavorite, true)
	mark(t, web, "beta", store.MarkArchived, true)
	got, err := web.ProjectMarks(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.ProjectMark{{Project: "delta", Favorite: true}, {Project: "gordon", Favorite: true, Color: "blue"},
		{Project: "gamma"}, {Project: "alpha", Archived: true}, {Project: "beta", Favorite: true, Archived: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ProjectMarks = %+v, want %+v", got, want)
	}
}

func TestMarkProjectSetsOneMarkAndRecordsWho(t *testing.T) {
	owner, web, dbURL := markStore(t)
	seed := gordonSettings()
	seed.Project, seed.Color = "gamma", "green"
	if _, err := owner.SeedProjectSettings(ctx, []store.ProjectSettings{seed}); err != nil {
		t.Fatal(err)
	}
	if m := mark(t, web, "gamma", store.MarkFavorite, true); m != (store.ProjectMark{Project: "gamma", Favorite: true, Color: "green"}) {
		t.Fatalf("first mark = %+v", m)
	}
	if m := mark(t, web, "gamma", store.MarkArchived, true); m != (store.ProjectMark{Project: "gamma", Favorite: true,
		Archived: true, Color: "green"}) {
		t.Fatalf("archive = %+v, want the favorite kept", m)
	}
	if _, err := web.MarkProject(ctx, "gamma", store.MarkFavorite, false, "other", nil); err != nil {
		t.Fatal(err)
	}
	var by string
	var favorite, archived bool
	storetest.QueryRow(t, dbURL, "SELECT favorite, archived, updated_by FROM project_marks WHERE project = 'gamma'",
		nil, &favorite, &archived, &by)
	if favorite || !archived || by != "other" {
		t.Fatalf("row = favorite %v archived %v by %q, want unfavorited, archived, by other", favorite, archived, by)
	}
}

func TestProjectMarksListConfiguredProjectsWithoutTasks(t *testing.T) {
	_, web, _ := markStore(t)
	if m, err := web.MarkProject(ctx, "rgb", store.MarkFavorite, true, marker, []string{"rgb", "gamma"}); err != nil ||
		m != (store.ProjectMark{Project: "rgb", Favorite: true}) {
		t.Fatalf("MarkProject(rgb) = %+v, %v; want rgb a favorite", m, err)
	}
	got, err := web.ProjectMarks(ctx, []string{"zeta", "rgb", "gamma"})
	if err != nil {
		t.Fatal(err)
	}
	want := []store.ProjectMark{{Project: "rgb", Favorite: true}, {Project: "alpha"}, {Project: "beta"},
		{Project: "delta"}, {Project: "gamma"}, {Project: "gordon"}, {Project: "zeta"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ProjectMarks = %+v, want %+v", got, want)
	}
}

func TestMarkProjectRefusals(t *testing.T) {
	_, web, dbURL := markStore(t)
	if _, err := web.MarkProject(ctx, "courge", store.MarkFavorite, true, marker, []string{"vigie"}); !errors.Is(err, store.ErrNoProject) {
		t.Errorf("project without tasks = %v, want ErrNoProject", err)
	}
	if _, err := web.MarkProject(ctx, "gamma", store.MarkArchived, true, "", nil); !errors.Is(err, store.ErrNoMarker) {
		t.Errorf("no marker = %v, want ErrNoMarker", err)
	}
	if _, err := web.MarkProject(ctx, "gamma", "pinned", true, marker, nil); err == nil ||
		err.Error() != `unknown project mark "pinned"` {
		t.Errorf("unknown mark = %v", err)
	}
	var n int
	storetest.QueryRow(t, dbURL, "SELECT count(*) FROM project_marks", nil, &n)
	if n != 0 {
		t.Fatalf("%d rows stored, want none", n)
	}
}

func TestTasksHideArchivedLeavesArchivedProjectsOut(t *testing.T) {
	_, web, _ := markStore(t)
	mark(t, web, "alpha", store.MarkArchived, true)
	mark(t, web, "beta", store.MarkFavorite, true)
	mark(t, web, "gamma", store.MarkArchived, true)
	mark(t, web, "gamma", store.MarkArchived, false)
	q := store.TaskQuery{Statuses: []store.TaskStatus{store.StatusBacklog}, Limit: 10, HideArchived: true}
	ids := func(q store.TaskQuery) ([]int64, int) {
		t.Helper()
		views, totals, err := web.Tasks(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, v := range views {
			out = append(out, v.Row.Key)
		}
		slices.Sort(out)
		return out, totals[store.TaskLane{Status: store.StatusBacklog}]
	}
	if got, total := ids(q); !slices.Equal(got, []int64{101, 103, 104, 105, 106}) || total != 5 {
		t.Errorf("hidden = %v (total %d), want every task but alpha's 102", got, total)
	}
	q.Project, q.HideArchived = "alpha", false
	if got, _ := ids(q); !slices.Equal(got, []int64{102}) {
		t.Errorf("alpha's own = %v, want 102", got)
	}
	q.Project = ""
	if got, total := ids(q); len(got) != 6 || total != 6 {
		t.Errorf("not hidden = %v (total %d), want all six", got, total)
	}
}

func TestGrantWebMarkRightsAreExact(t *testing.T) {
	_, web, dbURL, name := webRole(t)
	mark(t, web, "gordon", store.MarkFavorite, true)
	conn := roleConn(t, dbURL, name)
	for _, q := range []string{
		"DELETE FROM project_marks",
		"UPDATE project_marks SET project = 'other'",
		"TRUNCATE project_marks",
		"INSERT INTO project_marks (project, updated_by, updated_at) VALUES ('x', 'eric', now())",
	} {
		if _, err := conn.Exec(ctx, q); !denied(err) {
			t.Errorf("web %s = %v, want permission denied", q, err)
		}
	}
}

func TestGrantNoOtherRoleTouchesProjectMarks(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	receiver, worker := role(t, dbURL), role(t, dbURL)
	if err := owner.Grant(ctx, store.Roles{Receiver: receiver, Worker: worker}); err != nil {
		t.Fatal(err)
	}
	for _, r := range []string{receiver, worker} {
		conn := roleConn(t, dbURL, r)
		for _, q := range []string{"SELECT project FROM project_marks",
			"INSERT INTO project_marks (project, updated_by) VALUES ('x', 'eric')",
			"UPDATE project_marks SET archived = true"} {
			if _, err := conn.Exec(ctx, q); !denied(err) {
				t.Errorf("%s: %s = %v, want permission denied", r, q, err)
			}
		}
	}
}

// runDeliveriesV2Version is 0021_run_deliveries.sql, the last v2 migration before
// 0022_project_marks.sql.
const runDeliveriesV2Version = 21

// TestProjectMarksMigrateAfterRunDeliveries: a database a release without
// the marks migrated applies 0022_project_marks.sql and reaches this
// binary's versions, with no task's project marked.
func TestProjectMarksMigrateAfterRunDeliveries(t *testing.T) {
	dbURL := storetest.Database(t)
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateV2To(ctx, runDeliveriesV2Version); err != nil {
		t.Fatal(err)
	}
	const exists = "SELECT to_regclass('project_marks') IS NOT NULL"
	var before, after bool
	storetest.QueryRow(t, dbURL, exists, nil, &before)
	if before {
		t.Fatal("project_marks exists before 0022")
	}
	latest := store.LatestVersions()
	if n, err := s.Migrate(ctx); n != latest.V2-runDeliveriesV2Version || err != nil {
		t.Fatalf("Migrate = %d, %v; want the %d v2 migrations after %04d", n, err, latest.V2-runDeliveriesV2Version,
			runDeliveriesV2Version)
	}
	storetest.QueryRow(t, dbURL, exists, nil, &after)
	if !after {
		t.Fatal("project_marks missing after the migration")
	}
}
