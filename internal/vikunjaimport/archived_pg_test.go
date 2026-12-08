package vikunjaimport

import (
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/upstream"
)

// archive marks the fake's projects ids archived, as Vikunja lists them.
func (f *fakeVikunja) archive(ids ...int64) {
	for i := range f.projects {
		if slices.Contains(ids, f.projects[i].ID) {
			f.projects[i].Archived = true
		}
	}
}

// TestArchivedProjectsTasksAreImported: the tasks of an archived project,
// routed or not, are listed and imported (Vikunja's global listing hides
// them), and the report says the project is archived.
func TestArchivedProjectsTasksAreImported(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	fake.archive(alphaID, oldID)
	im := testImporter(t, s, fake)
	opts := Options{Write: true, Unrouted: UnroutedArchive}
	written := run(t, im, opts)
	if n := written.Problems(); n != 0 {
		t.Fatalf("write problems %d: %+v", n, projectOf(t, written, "alpha"))
	}
	rep := verifyClean(t, im, opts)
	alpha, old := projectOf(t, rep, "alpha"), projectOf(t, rep, ArchiveProjectPrefix+"Old")
	if alpha.Open != 1 || alpha.Closed != 1 || !alpha.Archived || old.Open != 1 || !old.Archived {
		t.Fatalf("alpha %+v\nold %+v", alpha, old)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id IN (1, 2, 5)`); n != 3 {
		t.Fatalf("%d of the archived projects' 3 tasks imported", n)
	}
	var b strings.Builder
	rep.Print(&b)
	if !strings.Contains(b.String(), `project "alpha" (vikunja 10, routed; ARCHIVED in Vikunja): 2 tasks`) {
		t.Fatalf("report does not say alpha is archived:\n%s", b.String())
	}
}

// TestListingCrossCheck: a task the project's listing misses but the
// global one lists is a difference and a problem, by task.
func TestListingCrossCheck(t *testing.T) {
	s, _ := storetest.Open(t)
	fake := world()
	fake.unlisted[3] = true
	rep := run(t, testImporter(t, s, fake), Options{Write: true})
	beta := projectOf(t, rep, "beta")
	want := []string{"task 3: in the global listing, not in the project's"}
	if !slices.Equal(beta.Listing, want) || rep.Problems() == 0 || rep.Differences() == 0 {
		t.Fatalf("beta listing %v, %d problems; want %v", beta.Listing, rep.Problems(), want)
	}
	if alpha := projectOf(t, rep, "alpha"); len(alpha.Listing) != 0 {
		t.Fatalf("alpha listing %v", alpha.Listing)
	}
}

// TestEmptyArchivedProjectNeedsTheOwner: an archived project listing no
// task fails the verify until the owner names it empty.
func TestEmptyArchivedProjectNeedsTheOwner(t *testing.T) {
	s, _ := storetest.Open(t)
	fake := world()
	const emptyID = 30
	fake.projects = append(fake.projects, upstream.Project{ID: emptyID, Title: "Empty", Archived: true})
	im := testImporter(t, s, fake)
	opts := Options{Write: true, Unrouted: UnroutedArchive}
	run(t, im, opts)
	rep := run(t, im, Options{Unrouted: UnroutedArchive})
	empty := projectOf(t, rep, ArchiveProjectPrefix+"Empty")
	if len(empty.Listing) != 1 || !strings.Contains(empty.Listing[0], "--empty-archived-project=30") ||
		rep.Differences() != 1 {
		t.Fatalf("empty archived project: listing %v, %d differences", empty.Listing, rep.Differences())
	}
	opts.EmptyArchived = []int64{emptyID}
	verifyClean(t, im, opts)
}

// TestTaskAtWorkIsLeftLive: a closed task whose pull request is open is
// not archived: every run lists it, the verify counts it, and once its
// pull request is closed the next write archives it.
func TestTaskAtWorkIsLeftLive(t *testing.T) {
	s, _ := storetest.Open(t)
	fake := world()
	label := testConfig().Policy.PROpenLabel
	if label == "" {
		t.Fatal("no pull request label configured")
	}
	fake.edit(2, func(it *upstream.ImportTask) { it.Task.Labels = append(it.Task.Labels, label) })
	im := testImporter(t, s, fake)
	run(t, im, Options{Write: true})
	rep := verifyClean(t, im, Options{})
	want := []string{"task 2: not archived: pull request open (label " + label + ")"}
	if alpha := projectOf(t, rep, "alpha"); !slices.Equal(alpha.Held, want) || rep.Held() != 1 {
		t.Fatalf("held %v, want %v", alpha.Held, want)
	}
	if s.Ledger(ctx).TaskArchived(2) {
		t.Fatal("a task with its pull request open was archived")
	}
	fake.edit(2, func(it *upstream.ImportTask) {
		it.Task.Labels = slices.DeleteFunc(it.Task.Labels, func(l string) bool { return l == label })
	})
	run(t, im, Options{Write: true})
	if rep := verifyClean(t, im, Options{}); rep.Held() != 0 || !s.Ledger(ctx).TaskArchived(2) {
		t.Fatalf("held %d, archived %v once free", rep.Held(), s.Ledger(ctx).TaskArchived(2))
	}
}

// TestPseudoProjectsAndTitleClashes: Vikunja's pseudo-projects are
// skipped and reported; two unrouted projects of one title are told
// apart by their Vikunja ids.
func TestPseudoProjectsAndTitleClashes(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	const twinID = 21
	fake.projects = append(fake.projects, upstream.Project{ID: -1, Title: "Favorites"},
		upstream.Project{ID: -2, Title: "My filter"}, upstream.Project{ID: twinID, Title: "Old"})
	fake.task(6, twinID, true)
	im := testImporter(t, s, fake)
	opts := Options{Write: true, Unrouted: UnroutedArchive}
	rep := run(t, im, opts)
	if len(rep.Skipped) != 2 || !strings.Contains(rep.Skipped[0], `"Favorites" (vikunja -1): a pseudo-project`) {
		t.Fatalf("skipped %v", rep.Skipped)
	}
	for _, p := range rep.Projects {
		if p.VikunjaID <= 0 {
			t.Fatalf("pseudo-project %+v imported", p)
		}
	}
	verifyClean(t, im, Options{Unrouted: UnroutedArchive})
	var a, b string
	storetest.QueryRow(t, dbURL, `SELECT project FROM tasks WHERE vikunja_id = 5`, nil, &a)
	storetest.QueryRow(t, dbURL, `SELECT project FROM tasks WHERE vikunja_id = 6`, nil, &b)
	if a != ArchiveProjectPrefix+"Old (vikunja 20)" || b != ArchiveProjectPrefix+"Old (vikunja 21)" {
		t.Fatalf("projects %q and %q", a, b)
	}
	var out strings.Builder
	rep.Print(&out)
	if !strings.Contains(out.String(), "skipped \"My filter\" (vikunja -2)") {
		t.Fatalf("report:\n%s", out.String())
	}
}
