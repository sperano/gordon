package vikunjaimport

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
	"github.com/sperano/gordon/internal/tasksync"
	"github.com/sperano/gordon/internal/upstream"
)

// syncer is the worker's task sync over the same fake.
func syncer(s *store.Store, fake *fakeVikunja) *tasksync.Syncer {
	return &tasksync.Syncer{Vikunja: fake, Store: s, Config: testConfig(), Metrics: metrics.New(),
		Log: slog.New(slog.DiscardHandler)}
}

// TestImportAlongsideTheTaskSync: the task sync running throughout the
// import never runs a pass while the import reads and writes a task,
// and after both the verify is clean and a sync pass changes nothing.
func TestImportAlongsideTheTaskSync(t *testing.T) {
	s, _ := storetest.Open(t)
	fake := world()
	sy := syncer(s, fake)
	var mu sync.Mutex
	var overlapped []int64
	fake.onRead = func(id int64) {
		ran, err := s.WithTaskSyncPass(ctx, func(context.Context) error { return nil })
		if err != nil || ran {
			mu.Lock()
			overlapped = append(overlapped, id)
			mu.Unlock()
		}
	}
	stop := make(chan struct{})
	done := make(chan error, 1)
	// stopSync ends the loop and waits for it, on every exit path (a
	// failed run included, before the store's cleanup).
	stopSync := sync.OnceValue(func() error { close(stop); return <-done })
	t.Cleanup(func() { _ = stopSync() })
	go func() {
		for {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			if err := sy.Once(ctx); err != nil {
				done <- err
				return
			}
		}
	}()
	im := testImporter(t, s, fake)
	run(t, im, Options{Write: true})
	if err := stopSync(); err != nil {
		t.Fatalf("task sync: %v", err)
	}
	if len(overlapped) > 0 {
		t.Fatalf("a sync pass ran during the import's read of tasks %v", overlapped)
	}
	fake.onRead = nil
	if err := sy.Once(ctx); err != nil {
		t.Fatal(err)
	}
	verifyClean(t, im, Options{})
}

// TestTransientFailuresAreRetried: a read that fails a few times is
// retried; one that keeps failing fails its task only, and the next run
// imports it.
func TestTransientFailuresAreRetried(t *testing.T) {
	s, _ := storetest.Open(t)
	fake := world()
	fake.transient["comments/1"] = DefaultAttempts - 1
	fake.transient["attachment/11"] = 1
	fake.transient["comments/3"] = DefaultAttempts
	im := testImporter(t, s, fake)
	rep := run(t, im, Options{Write: true})
	if a := projectOf(t, rep, "alpha"); len(a.Failed) != 0 {
		t.Fatalf("alpha failed %v", a.Failed)
	}
	beta := projectOf(t, rep, "beta")
	if len(beta.Failed) != 1 || !strings.Contains(beta.Failed[0], "task 3") || rep.Problems() != 1 {
		t.Fatalf("beta failed %v, want task 3", beta.Failed)
	}
	run(t, im, Options{Write: true})
	verifyClean(t, im, Options{})
}

// TestEditsInVikunjaAreFollowed: a comment edited, a relation removed
// and a task closed since the last write are differences a verify
// reports and the next write settles.
func TestEditsInVikunjaAreFollowed(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	im := testImporter(t, s, fake)
	run(t, im, Options{Write: true})
	before := verifyClean(t, im, Options{})
	fake.mu.Lock()
	fake.comments[1][0].Body = "<p>first, edited</p>"
	fake.mu.Unlock()
	fake.edit(3, func(it *upstream.ImportTask) { it.Task.Done = true })
	fake.edit(2, func(it *upstream.ImportTask) { it.Task.Relations.Parents = nil; it.Relations = nil })
	fake.edit(1, func(it *upstream.ImportTask) { it.Task.Relations.Subtasks = nil; delete(it.Relations, "subtask") })
	rep := run(t, im, Options{})
	alpha, beta := projectOf(t, rep, "alpha"), projectOf(t, rep, "beta")
	if alpha.Comments.Change != 1 || alpha.RelationsRemoved != 1 || beta.Tasks.Change != 1 {
		t.Fatalf("alpha %+v\nbeta %+v", alpha, beta)
	}
	run(t, im, Options{Write: true})
	after := verifyClean(t, im, Options{})
	if projectOf(t, after, "alpha").BodyDigest() == projectOf(t, before, "alpha").BodyDigest() {
		t.Fatal("alpha's body digest unchanged by an edited comment")
	}
	if projectOf(t, after, "beta").BodyDigest() != projectOf(t, before, "beta").BodyDigest() {
		t.Fatal("beta's body digest changed with no body edited")
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE body = '<p>first, edited</p>'`); n != 1 {
		t.Fatalf("%d edited comments, want 1", n)
	}
	if !s.Ledger(ctx).TaskArchived(3) {
		t.Fatal("a task closed since is not archived")
	}
}

// TestAttachmentsWithoutContent: one over the cap and one gone are
// recorded without content; the body linking the large one keeps
// Vikunja's link; the verify reports them and passes.
func TestAttachmentsWithoutContent(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	fake.gone[21] = true
	im := testImporter(t, s, fake)
	opts := Options{Write: true, MaxAttachmentBytes: int64(len(png)) - 1}
	run(t, im, opts)
	rep := verifyClean(t, im, opts)
	if a := projectOf(t, rep, "alpha"); a.WithoutContent[store.MissingTooLarge] != 1 ||
		a.WithoutContent[store.MissingGone] != 1 {
		t.Fatalf("without content %v", a.WithoutContent)
	}
	var desc string
	storetest.QueryRow(t, dbURL, `SELECT description FROM tasks WHERE vikunja_id = 1`, nil, &desc)
	if !strings.Contains(desc, attachmentURL(1, 11)) {
		t.Fatalf("description %q lost the link of an attachment not stored", desc)
	}
}

// TestTaskMovedSinceListed: a task moved to another project between the
// listing and its write is not written under its former project.
func TestTaskMovedSinceListed(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	fake.onRead = func(id int64) {
		if id == 3 {
			fake.edit(3, func(it *upstream.ImportTask) { it.Task.ProjectID = alphaID })
		}
	}
	rep := run(t, testImporter(t, s, fake), Options{Write: true})
	beta := projectOf(t, rep, "beta")
	if len(beta.Failed) != 1 || !strings.Contains(beta.Failed[0], errMoved.Error()) {
		t.Fatalf("beta failed %v", beta.Failed)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 3`); n != 0 {
		t.Fatal("the moved task was written")
	}
}

// TestForeignEntryIsAConflict: a comment key Gordon holds on another
// task is reported, not overwritten, and fails the write.
func TestForeignEntryIsAConflict(t *testing.T) {
	s, dbURL := storetest.Open(t)
	if _, err := s.SyncTasks(ctx, []store.TaskRow{{VikunjaID: 3, Project: "beta", Title: "T", Mode: store.ModeDo}}, nil); err != nil {
		t.Fatal(err)
	}
	storetest.Exec(t, dbURL, `INSERT INTO transcript_entries (vikunja_id, at, source, kind, body, key)
		VALUES (3, now(), 'vikunja', 'comment', 'x', 'vikunja/comment/101')`)
	rep := run(t, testImporter(t, s, world()), Options{Write: true})
	alpha := projectOf(t, rep, "alpha")
	if len(alpha.Conflicts) != 1 || rep.Problems() == 0 {
		t.Fatalf("conflicts %v", alpha.Conflicts)
	}
	var body string
	storetest.QueryRow(t, dbURL, `SELECT body FROM transcript_entries WHERE key = 'vikunja/comment/101'`, nil, &body)
	if body != "x" {
		t.Fatalf("foreign entry rewritten to %q", body)
	}
}

// TestProjectsListFailureIsADifference: without the projects listing the
// unrouted projects are not counted, which a verify fails on.
func TestProjectsListFailureIsADifference(t *testing.T) {
	s, _ := storetest.Open(t)
	fake := world()
	fake.transient["projects"] = DefaultAttempts
	rep := run(t, testImporter(t, s, fake), Options{})
	if rep.ProjectsError == "" || rep.Differences() == 0 {
		t.Fatalf("projects error %q, %d differences; want it reported and counted", rep.ProjectsError, rep.Differences())
	}
}

// TestUnmodeledEditRefreshesTheSnapshot: a field Gordon does not model
// (only in the snapshot) changed in Vikunja is a difference the verify
// reports and the next write stores; what only a single read has is no
// difference.
func TestUnmodeledEditRefreshesTheSnapshot(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	fake.single = map[string]any{"subscription": map[string]any{"id": 1}}
	im := testImporter(t, s, fake)
	run(t, im, Options{Write: true})
	fake.fields[1] = map[string]any{"priority": 4, "due_date": "2026-12-24T00:00:00Z"}
	fake.edit(1, func(*upstream.ImportTask) {})
	rep := run(t, im, Options{})
	alpha := projectOf(t, rep, "alpha")
	if alpha.Tasks.Change != 1 || !slices.Contains(alpha.Differences, "task 1: snapshot") {
		t.Fatalf("alpha %+v", alpha)
	}
	run(t, im, Options{Write: true})
	verifyClean(t, im, Options{})
	if n := count(t, dbURL, `SELECT count(*) FROM vikunja_imports WHERE vikunja_id = 1 AND snapshot->>'priority' = '4'`); n != 1 {
		t.Fatal("the snapshot was not refreshed")
	}
}

// TestAttachmentWithoutContentIsFetchedAgain: an attachment recorded
// without content is fetched again by a later write (a larger cap, back
// upstream), its row replaced and the links to it rewritten; until then
// every run lists it.
func TestAttachmentWithoutContentIsFetchedAgain(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	fake.gone[21] = true
	im := testImporter(t, s, fake)
	small := Options{Write: true, MaxAttachmentBytes: int64(len(png)) - 1}
	run(t, im, small)
	rep := run(t, im, Options{MaxAttachmentBytes: small.MaxAttachmentBytes})
	alpha := projectOf(t, rep, "alpha")
	want := []string{"task 1: attachment 11, 15 bytes: too_large", "task 2: attachment 21, 4 bytes: not_found"}
	if !slices.Equal(alpha.MissingContent, want) || alpha.Retry != 1 || rep.MissingContent() != 2 {
		t.Fatalf("without content %v, retry %d; want %v and the gone one only retried", alpha.MissingContent,
			alpha.Retry, want)
	}
	fake.gone[21] = false
	run(t, im, Options{Write: true})
	rep = verifyClean(t, im, Options{})
	if a := projectOf(t, rep, "alpha"); len(a.MissingContent) != 0 || a.WithoutContent != nil || rep.MissingContent() != 0 {
		t.Fatalf("after the retry: %v %v", a.MissingContent, a.WithoutContent)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM task_attachments WHERE bytes IS NOT NULL`); n != 2 {
		t.Fatalf("%d attachments with content, want 2", n)
	}
	var desc string
	storetest.QueryRow(t, dbURL, `SELECT description FROM tasks WHERE vikunja_id = 1`, nil, &desc)
	if !strings.Contains(desc, AttachmentRoute) || strings.Contains(desc, testAPI) {
		t.Fatalf("description %q not rewritten to the stored attachment", desc)
	}
}

// TestNULIsStripped: a NUL in a title, a description, a comment and the
// task object is stripped (Postgres refuses it), the task counted, and a
// verify is clean.
func TestNULIsStripped(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	fake.fields[3] = map[string]any{"hex_color": "ff\x00ff"}
	fake.edit(3, func(it *upstream.ImportTask) {
		it.Task.Title, it.Task.Description = "T\x00itle", "<p>d\x00</p>"
	})
	fake.comment(3, 301, testOwner, "<p>nul\x00</p>")
	im := testImporter(t, s, fake)
	if rep := run(t, im, Options{Write: true}); rep.Problems() != 0 || projectOf(t, rep, "beta").NULStripped != 1 {
		t.Fatalf("write: %+v", projectOf(t, rep, "beta"))
	}
	verifyClean(t, im, Options{})
	var title, desc, color string
	storetest.QueryRow(t, dbURL, `SELECT t.title, t.description, i.snapshot->>'hex_color' FROM tasks t
		JOIN vikunja_imports i USING (vikunja_id) WHERE t.vikunja_id = 3`, nil, &title, &desc, &color)
	if title != "Title" || desc != "<p>d</p>" || color != "ffff" {
		t.Fatalf("stored %q %q %q", title, desc, color)
	}
}

// TestProjectAndCommentEditsAreKept: an imported project's object and
// views are kept, an edit of its description is a difference the next
// write keeps, and a comment's edit time is kept and followed.
func TestProjectAndCommentEditsAreKept(t *testing.T) {
	s, dbURL := storetest.Open(t)
	fake := world()
	edited := fakeBase.Add(48 * time.Hour)
	fake.comments[1][0].Updated = edited
	im := testImporter(t, s, fake)
	run(t, im, Options{Write: true})
	verifyClean(t, im, Options{})
	if n := count(t, dbURL, `SELECT count(*) FROM vikunja_project_imports WHERE views->'buckets' ? '10'`); n != 1 {
		t.Fatalf("%d alpha project snapshots with its buckets", n)
	}
	if n := count(t, dbURL, `SELECT count(*) FROM transcript_entries WHERE key = 'vikunja/comment/101'
		AND source_updated_at = $1`, edited); n != 1 {
		t.Fatal("the comment's edit time was not kept")
	}
	fake.descriptions[alphaID] = "<p>new</p>"
	fake.mu.Lock()
	fake.comments[1][0].Updated = edited.Add(time.Hour)
	fake.mu.Unlock()
	alpha := projectOf(t, run(t, im, Options{}), "alpha")
	if alpha.Comments.Change != 1 || !slices.ContainsFunc(alpha.Differences, func(d string) bool {
		return strings.HasPrefix(d, "project: ")
	}) {
		t.Fatalf("alpha %+v", alpha)
	}
	run(t, im, Options{Write: true})
	verifyClean(t, im, Options{})
	if n := count(t, dbURL, `SELECT count(*) FROM vikunja_project_imports WHERE snapshot->>'description' = '<p>new</p>'`); n != 1 {
		t.Fatal("the project's new description was not kept")
	}
}

// TestAttachmentListingIsChecked: a listing that misses an attachment
// (unordered pages) is listed again until it meets Vikunja's count, or,
// without a count, until two listings agree; one that never does is a
// doubt that fails the run.
func TestAttachmentListingIsChecked(t *testing.T) {
	for _, c := range []struct {
		name     string
		noCount  bool
		misses   int
		rotating bool
		doubt    string
	}{
		{"count met after a relist", false, 1, false, ""},
		{"count met by merging unstable listings", false, 0, true, ""},
		{"no count, listings agree", true, 1, false, ""},
		{"count never met", false, attachmentRelists + 1, false, "task 1: attachments: 1 listed, Vikunja counts 2"},
		{"no count, listings never agree", true, 0, true, "task 1: attachments: no count, and 4 listings never agreed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, dbURL := storetest.Open(t)
			fake := world()
			fake.attach(1, 12, "text/plain", []byte("second"))
			fake.noCount, fake.missing[1] = c.noCount, c.misses
			if c.rotating {
				fake.rotating[1] = 1
			}
			rep := run(t, testImporter(t, s, fake), Options{Write: true})
			alpha := projectOf(t, rep, "alpha")
			if c.doubt == "" {
				if len(alpha.Listing) != 0 || count(t, dbURL, `SELECT count(*) FROM task_attachments WHERE vikunja_id = 12`) != 1 {
					t.Fatalf("listing %v; want attachment 12 imported", alpha.Listing)
				}
				return
			}
			if !slices.Equal(alpha.Listing, []string{c.doubt}) || rep.Problems() == 0 {
				t.Fatalf("listing %v, want %q", alpha.Listing, c.doubt)
			}
		})
	}
}

// TestDescriptionEditedInGordonIsKept: a description edited in Gordon
// after the import is no difference to verify, and a later write keeps
// it whatever Vikunja's says.
func TestDescriptionEditedInGordonIsKept(t *testing.T) {
	s, dbURL := storetest.Open(t)
	im := testImporter(t, s, world())
	run(t, im, Options{Write: true})
	storetest.Exec(t, dbURL, `UPDATE tasks SET description = 'mine', description_format = 'markdown',
		description_edited_at = now() WHERE vikunja_id = 1`)
	verifyClean(t, im, Options{})
	run(t, im, Options{Write: true})
	if n := count(t, dbURL, `SELECT count(*) FROM tasks WHERE vikunja_id = 1 AND description = 'mine'
		AND description_format = 'markdown'`); n != 1 {
		t.Fatal("the import overwrote the description edited in Gordon")
	}
}
