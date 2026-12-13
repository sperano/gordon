package fonderieimport_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/sperano/gordon/internal/fonderieimport"
	"github.com/sperano/gordon/internal/fonderieimport/fonderietest"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// fullBuild sets every column fonderie and Gordon share.
const fullBuild = `INSERT INTO builds (id, image, environment, kind, ref, branch, sha, state, requested_by, source,
	not_before, created_at, started_at, finished_at, task_name, task_uid, attempt, result, reason, first_seen_at,
	merged_ids, cancelled_by, rate_limited_attempts) VALUES ('full', 'agent', 'prod', 'branch-head', 'main', 'main',
	'abc123', 'failed', 'push', 'push', '2026-01-01T00:00:30Z', '2026-01-01T00:00:00Z', '2026-01-01T00:01:00Z',
	'2026-01-01T00:02:00Z', 'image-build-agent-full-0123abcd-a2', 'uid-1', 2, '{"status":"failed","b":[1]}',
	'build-failed', '2025-12-31T23:59:00Z', '{older,old}', 'eric', 1)`

func read(t *testing.T, url string) fonderieimport.Snapshot {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	snap, err := fonderieimport.Read(context.Background(), conn)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func ids(bs []store.ImageBuild) []string {
	var out []string
	for _, b := range bs {
		out = append(out, b.ID)
	}
	return out
}

func at(s string) *time.Time {
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &v
}

func TestReadCountsActiveBuildsAndReadsFinishedOnesOldestFirst(t *testing.T) {
	url := fonderietest.Database(t)
	storetest.Exec(t, url, fullBuild)
	fonderietest.Insert(t, url, "later", "succeeded", "2026-01-02T00:00:00Z")
	fonderietest.Insert(t, url, "earlier", "cancelled", "2025-12-01T00:00:00Z")
	fonderietest.Insert(t, url, "q1", "queued", "2026-01-03T00:00:00Z")
	fonderietest.Insert(t, url, "q2", "queued", "2026-01-03T00:00:00Z")
	fonderietest.Insert(t, url, "r1", "running", "2026-01-03T00:00:00Z")
	snap := read(t, url)
	want := map[store.BuildState]int{store.BuildQueued: 2, store.BuildRunning: 1}
	if len(snap.Active) != len(want) || snap.Active[store.BuildQueued] != 2 || snap.Active[store.BuildRunning] != 1 {
		t.Fatalf("active %v, want %v", snap.Active, want)
	}
	if got := ids(snap.Finished); !slices.Equal(got, []string{"earlier", "full", "later"}) {
		t.Fatalf("finished %v, want earlier, full, later", got)
	}
	f := snap.Finished[1]
	if f.Image != "agent" || f.Environment != "prod" || f.Kind != store.BuildBranchHead || f.Ref != "main" ||
		f.Branch != "main" || f.SHA != "abc123" || f.State != store.BuildFailed || f.RequestedBy != "push" ||
		f.Source != store.BuildSourcePush || !f.NotBefore.Equal(*at("2026-01-01T00:00:30Z")) ||
		!f.CreatedAt.Equal(*at("2026-01-01T00:00:00Z")) || !f.StartedAt.Equal(*at("2026-01-01T00:01:00Z")) ||
		!f.FinishedAt.Equal(*at("2026-01-01T00:02:00Z")) || f.TaskName != "image-build-agent-full-0123abcd-a2" ||
		f.TaskUID != "uid-1" || f.Attempt != 2 || string(f.Result) != `{"b": [1], "status": "failed"}` ||
		f.Reason != "build-failed" || !f.FirstSeenAt.Equal(*at("2025-12-31T23:59:00Z")) ||
		!slices.Equal(f.MergedIDs, []string{"older", "old"}) || f.CancelledBy != "eric" {
		t.Fatalf("full build read as %+v", f)
	}
	e := snap.Finished[0]
	if e.Branch != "" || e.SHA != "" || e.NotBefore != nil || e.StartedAt != nil || e.FinishedAt != nil ||
		e.TaskName != "" || e.TaskUID != "" || e.Result != nil || e.Reason != "" || e.FirstSeenAt != nil ||
		e.MergedIDs != nil || e.CancelledBy != "" || e.Attempt != 1 {
		t.Fatalf("NULL columns read as %+v", e)
	}
}

func TestRefuseNamesEachActiveState(t *testing.T) {
	snap := fonderieimport.Snapshot{Active: map[store.BuildState]int{store.BuildRunning: 1, store.BuildQueued: 2,
		store.BuildWaiting: 3}}
	err := snap.Refuse()
	want := "fonderie has builds not finished: 2 queued, 3 waiting, 1 running; drain it first"
	if !errors.Is(err, fonderieimport.ErrActive) || err.Error() != want {
		t.Fatalf("error %v, want %q", err, want)
	}
	if err := (fonderieimport.Snapshot{Active: map[store.BuildState]int{}}).Refuse(); err != nil {
		t.Fatalf("no active build refused: %v", err)
	}
}

func TestRunRefusesWhileFonderieHasActiveBuildsAndWritesNothing(t *testing.T) {
	url := fonderietest.Database(t)
	fonderietest.Insert(t, url, "done", "succeeded", "2026-01-01T00:00:00Z")
	fonderietest.Insert(t, url, "wait", "waiting", "2026-01-02T00:00:00Z")
	s, _ := storetest.Open(t)
	rep, err := fonderieimport.Run(context.Background(), read(t, url), s.ImageBuilds(), true)
	if !errors.Is(err, fonderieimport.ErrActive) || rep.Imported != nil {
		t.Fatalf("error %v, imported %v; want refused before any write", err, rep.Imported)
	}
	if _, err := s.ImageBuilds().Get(context.Background(), "done"); !errors.Is(err, store.ErrBuildNotFound) {
		t.Fatalf("get done: %v, want not found", err)
	}
}

func TestRunWriteCopiesEveryColumnAndARerunCopiesNothing(t *testing.T) {
	url := fonderietest.Database(t)
	storetest.Exec(t, url, fullBuild)
	fonderietest.Insert(t, url, "plain", "superseded", "2026-01-02T00:00:00Z")
	s, _ := storetest.Open(t)
	ctx := context.Background()
	snap := read(t, url)
	rep, err := fonderieimport.Run(ctx, snap, s.ImageBuilds(), true)
	if err != nil || !slices.Equal(rep.Imported, []string{"full", "plain"}) || rep.Unchanged != nil || rep.Problems() != 0 {
		t.Fatalf("first run %+v, %v; want full and plain imported", rep, err)
	}
	got, err := s.ImageBuilds().Get(ctx, "full")
	if err != nil {
		t.Fatal(err)
	}
	want := snap.Finished[0]
	if got.SHA != want.SHA || got.TaskUID != "uid-1" || got.Attempt != 2 || got.CancelledBy != "eric" ||
		!got.CreatedAt.Equal(want.CreatedAt) || !got.FinishedAt.Equal(*want.FinishedAt) ||
		!slices.Equal(got.MergedIDs, []string{"older", "old"}) || string(got.Result) != string(want.Result) {
		t.Fatalf("Gordon's row %+v, want fonderie's %+v", got, want)
	}
	rep, err = fonderieimport.Run(ctx, read(t, url), s.ImageBuilds(), true)
	if err != nil || rep.Imported != nil || !slices.Equal(rep.Unchanged, []string{"full", "plain"}) || rep.Problems() != 0 {
		t.Fatalf("second run %+v, %v; want both unchanged", rep, err)
	}
}

func TestDryRunReportsWithoutWriting(t *testing.T) {
	url := fonderietest.Database(t)
	fonderietest.Insert(t, url, "one", "succeeded", "2026-01-01T00:00:00Z")
	s, _ := storetest.Open(t)
	rep, err := fonderieimport.Run(context.Background(), read(t, url), s.ImageBuilds(), false)
	if err != nil || !slices.Equal(rep.Imported, []string{"one"}) || rep.Write {
		t.Fatalf("dry run %+v, %v; want one to import", rep, err)
	}
	if _, err := s.ImageBuilds().Get(context.Background(), "one"); !errors.Is(err, store.ErrBuildNotFound) {
		t.Fatalf("get one after a dry run: %v, want not found", err)
	}
}

func TestRunLeavesAConflictingGordonBuildAsItIs(t *testing.T) {
	url := fonderietest.Database(t)
	fonderietest.Insert(t, url, "same-id", "succeeded", "2026-01-01T00:00:00Z")
	fonderietest.Insert(t, url, "other", "failed", "2026-01-02T00:00:00Z")
	s, _ := storetest.Open(t)
	ctx := context.Background()
	mine := store.ImageBuild{ID: "same-id", Image: "agent", Environment: "prod", Kind: store.BuildManual, Ref: "dev",
		State: store.BuildCancelled, RequestedBy: "eric", Source: store.BuildSourceAPI, CreatedAt: *at("2026-01-01T00:00:00Z")}
	if err := s.ImageBuilds().Insert(ctx, mine); err != nil {
		t.Fatal(err)
	}
	rep, err := fonderieimport.Run(ctx, read(t, url), s.ImageBuilds(), true)
	want := []fonderieimport.Conflict{{ID: "same-id", Columns: []string{"ref", "state"}}}
	if err != nil || !slices.Equal(rep.Imported, []string{"other"}) || len(rep.Conflicts) != 1 ||
		rep.Conflicts[0].ID != want[0].ID || !slices.Equal(rep.Conflicts[0].Columns, want[0].Columns) {
		t.Fatalf("run %+v, %v; want other imported and %+v", rep, err, want)
	}
	got, err := s.ImageBuilds().Get(ctx, "same-id")
	if err != nil || got.State != store.BuildCancelled || got.Ref != "dev" {
		t.Fatalf("Gordon's row %+v, %v; want it left cancelled on dev", got, err)
	}
}

func TestRunReportsABuildGordonRefusesAndImportsTheRest(t *testing.T) {
	url := fonderietest.Database(t)
	// fonderie's first schema allowed an id starting with a dash; Gordon's does not.
	fonderietest.Insert(t, url, "-dash", "succeeded", "2026-01-01T00:00:00Z")
	fonderietest.Insert(t, url, "fine", "succeeded", "2026-01-02T00:00:00Z")
	s, _ := storetest.Open(t)
	rep, err := fonderieimport.Run(context.Background(), read(t, url), s.ImageBuilds(), true)
	if err != nil || !slices.Equal(rep.Imported, []string{"fine"}) || len(rep.Invalid) != 1 || rep.Invalid[0].ID != "-dash" ||
		rep.Invalid[0].Reason != `invalid build: id "-dash" must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit` {
		t.Fatalf("run %+v, %v; want -dash invalid and fine imported", rep, err)
	}
}

func TestReportPrint(t *testing.T) {
	rep := fonderieimport.Report{Write: true, Read: 5, Imported: []string{"a", "b"}, Unchanged: []string{"c"},
		Conflicts: []fonderieimport.Conflict{{ID: "d", Columns: []string{"state", "result"}}},
		Invalid:   []fonderieimport.Invalid{{ID: "-e", Reason: "bad id"}}}
	var out bytes.Buffer
	rep.Print(&out)
	want := "fonderie finished builds: 5; imported: 2; unchanged: 1; conflicts: 1; invalid: 1\n" +
		"conflict d: Gordon's row differs in state, result; left as it is\n" +
		"invalid -e: bad id\n"
	if out.String() != want {
		t.Fatalf("report\n%s\nwant\n%s", out.String(), want)
	}
	out.Reset()
	fonderieimport.Report{Read: 1, Imported: []string{"a"}}.Print(&out)
	if want := "fonderie finished builds: 1; to import: 1; unchanged: 0; conflicts: 0; invalid: 0\n"; out.String() != want {
		t.Fatalf("dry run report %q, want %q", out.String(), want)
	}
}

// failingTarget fails every read, as a database gone would.
type failingTarget struct{}

var errGone = errors.New("database gone")

func (failingTarget) Get(context.Context, string) (store.ImageBuild, error) {
	return store.ImageBuild{}, errGone
}
func (failingTarget) Insert(context.Context, store.ImageBuild) error { return errGone }

func TestRunStopsOnADatabaseError(t *testing.T) {
	snap := fonderieimport.Snapshot{Finished: []store.ImageBuild{{ID: "a", Image: "i", Environment: "e",
		Kind: store.BuildManual, Ref: "main", State: store.BuildSucceeded, RequestedBy: "eric",
		Source: store.BuildSourceAPI, Result: json.RawMessage(`{}`)}}}
	_, err := fonderieimport.Run(context.Background(), snap, failingTarget{}, true)
	if !errors.Is(err, errGone) || err.Error() != "reading Gordon's build a: database gone" {
		t.Fatalf("error %v, want the read's", err)
	}
}

// insertFailing has no build and fails every insert.
type insertFailing struct{}

func (insertFailing) Get(_ context.Context, id string) (store.ImageBuild, error) {
	return store.ImageBuild{}, store.ErrBuildNotFound
}
func (insertFailing) Insert(context.Context, store.ImageBuild) error { return errGone }

func TestRunStopsOnAFailedInsert(t *testing.T) {
	snap := fonderieimport.Snapshot{Finished: []store.ImageBuild{{ID: "a", Image: "i", Environment: "e",
		Kind: store.BuildManual, Ref: "main", State: store.BuildSucceeded, RequestedBy: "eric",
		Source: store.BuildSourceAPI}}}
	rep, err := fonderieimport.Run(context.Background(), snap, insertFailing{}, true)
	if !errors.Is(err, errGone) || err.Error() != "importing build a: database gone" || rep.Imported != nil {
		t.Fatalf("error %v, imported %v; want the insert's error and nothing imported", err, rep.Imported)
	}
}
