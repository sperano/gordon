package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// buildT0 is the image build tests' start time, in whole seconds so that
// times read back (microseconds) equal those written.
var buildT0 = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

// finishedPerKey is buildqueue.FinishedPerKey, which the store's caller
// passes.
const finishedPerKey = 10

const (
	buildSHAA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	buildSHAB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	buildSHAC = "cccccccccccccccccccccccccccccccccccccccc"
)

// eachBuildStore runs fn on the image builds of an empty database.
func eachBuildStore(t *testing.T, fn func(t *testing.T, st store.ImageBuilds)) {
	t.Helper()
	s, _ := storetest.Open(t)
	fn(t, s.ImageBuilds())
}

func buildRow(id, image string, state store.BuildState, sec int) store.ImageBuild {
	return store.ImageBuild{ID: id, Image: image, Environment: "prod", Artifact: store.BuildArtifactImage,
		Kind: store.BuildManual, Ref: "main", State: state, RequestedBy: "eric", Source: store.BuildSourceAPI,
		CreatedAt: buildT0.Add(time.Duration(sec) * time.Second)}
}

func headBuildRow(id, branch string, state store.BuildState) store.ImageBuild {
	b := buildRow(id, "app", state, 0)
	b.Kind, b.Branch, b.SHA, b.Ref = store.BuildBranchHead, branch, buildSHAA, buildSHAA
	return b
}

func insertBuilds(t *testing.T, st store.ImageBuilds, bs ...store.ImageBuild) {
	t.Helper()
	for _, b := range bs {
		if err := st.Insert(context.Background(), b); err != nil {
			t.Fatalf("Insert(%s): %v", b.ID, err)
		}
	}
}

// buildUTC puts a row's times in UTC, as the tests write them.
func buildUTC(b store.ImageBuild) store.ImageBuild {
	b.CreatedAt = b.CreatedAt.UTC()
	for _, p := range []**time.Time{&b.NotBefore, &b.StartedAt, &b.FinishedAt, &b.FirstSeenAt} {
		if *p != nil {
			v := (**p).UTC()
			*p = &v
		}
	}
	return b
}

func buildIDs(bs []store.ImageBuild) []string {
	out := []string{}
	for _, b := range bs {
		out = append(out, b.ID)
	}
	return out
}

func wantBuildErr(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("err = %v, want %v", err, target)
	}
}

func TestStoreUpdateWritesTheMutableColumns(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		ctx := context.Background()
		insertBuilds(t, st, headBuildRow("p1", "main", store.BuildQueued))
		at := func(sec int) *time.Time { v := buildT0.Add(time.Duration(sec) * time.Second); return &v }
		want := headBuildRow("p1", "main", store.BuildFailed)
		want.Ref, want.SHA, want.Branch = buildSHAB, buildSHAB, "dev"
		want.NotBefore, want.StartedAt, want.FinishedAt, want.FirstSeenAt = at(1), at(2), at(3), at(4)
		want.TaskName, want.Attempt, want.Reason = "task-p1", 3, "bake failed"
		want.Result, want.MergedIDs = json.RawMessage(`{"status": "failed"}`), []string{"p2", "p3"}
		want.CancelledBy, want.TaskUID = "eric", "uid-p1"
		changed := want
		changed.Image, changed.RequestedBy, changed.Source = "other", "mallory", store.BuildSourceReconcile
		changed.Artifact = store.BuildArtifactTestFlight
		changed.CreatedAt = buildT0.Add(time.Hour)
		if err := st.Update(ctx, changed); err != nil {
			t.Fatal(err)
		}
		got, err := st.FindRequest(ctx, "p1")
		if err != nil {
			t.Fatal(err)
		}
		if got = buildUTC(got); !reflect.DeepEqual(got, want) {
			t.Fatalf("after Update =\n%+v\nwant\n%+v", got, want)
		}
		cleared := want
		cleared.MergedIDs, cleared.Result, cleared.NotBefore, cleared.TaskName = nil, nil, nil, ""
		cleared.SHA, cleared.Reason, cleared.CancelledBy = "", "", ""
		cleared.TaskUID = ""
		cleared.StartedAt, cleared.FinishedAt, cleared.FirstSeenAt = nil, nil, nil
		if err := st.Update(ctx, cleared); err != nil {
			t.Fatal(err)
		}
		got, _ = st.FindRequest(ctx, "p1")
		if got = buildUTC(got); !reflect.DeepEqual(got, cleared) {
			t.Fatalf("after clearing =\n%+v\nwant\n%+v", got, cleared)
		}
	})
}

func TestStoreInsertKeepsTheArtifactAnImageByDefault(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		ctx := context.Background()
		unset := buildRow("unset", "app", store.BuildQueued, 0)
		unset.Artifact = ""
		upload := buildRow("upload", "ios", store.BuildQueued, 1)
		upload.Artifact = store.BuildArtifactTestFlight
		insertBuilds(t, st, unset, upload)
		for id, want := range map[string]store.BuildArtifact{
			"unset": store.BuildArtifactImage, "upload": store.BuildArtifactTestFlight,
		} {
			got, err := st.Get(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if got.Artifact != want {
				t.Errorf("%s: artifact %q, want %q", id, got.Artifact, want)
			}
		}
	})
}

func TestStoreUpdateErrors(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		ctx := context.Background()
		wantBuildErr(t, st.Update(ctx, buildRow("nope", "app", store.BuildQueued, 0)), store.ErrBuildNotFound)
		insertBuilds(t, st, buildRow("x", "app", store.BuildQueued, 0))
		bad := buildRow("x", "app", store.BuildQueued, 0)
		bad.MergedIDs = []string{"Not_An_ID"}
		err := st.Update(ctx, bad)
		if !errors.Is(err, store.ErrBuildInvalid) || err.Error() != `invalid build x: merged id "Not_An_ID" must be 1 to 30 of [a-z0-9-], starting and ending with a letter or digit` {
			t.Fatalf("invalid merged id: %v", err)
		}
	})
}

func TestStoreKeepsOneRunningBuildPerKey(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		ctx := context.Background()
		insertBuilds(t, st, buildRow("r1", "app", store.BuildRunning, 0), buildRow("q1", "app", store.BuildQueued, 1),
			buildRow("other", "tool", store.BuildRunning, 2))
		wantBuildErr(t, st.Insert(ctx, buildRow("r2", "app", store.BuildRunning, 3)), store.ErrBuildConflict)
		wantBuildErr(t, st.Update(ctx, buildRow("q1", "app", store.BuildRunning, 1)), store.ErrBuildConflict)
		wantBuildErr(t, st.Insert(ctx, buildRow("r1", "app", store.BuildQueued, 0)), store.ErrBuildExists)
		if err := st.Update(ctx, buildRow("r1", "app", store.BuildSucceeded, 0)); err != nil {
			t.Fatal(err)
		}
		if err := st.Update(ctx, buildRow("q1", "app", store.BuildRunning, 1)); err != nil {
			t.Fatalf("once r1 finished: %v", err)
		}
		lab := buildRow("r3", "app", store.BuildRunning, 4)
		lab.Environment = "lab"
		if err := st.Insert(ctx, lab); err != nil {
			t.Fatalf("app/lab beside a running app/prod: %v", err)
		}
	})
}

func TestStoreKeepsOnePendingHeadPerBranch(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		ctx := context.Background()
		insertBuilds(t, st, headBuildRow("p1", "main", store.BuildWaiting), headBuildRow("d1", "dev", store.BuildQueued),
			headBuildRow("r1", "main", store.BuildRunning), buildRow("m1", "app", store.BuildQueued, 0))
		wantBuildErr(t, st.Insert(ctx, headBuildRow("p2", "main", store.BuildQueued)), store.ErrBuildConflict)
		wantBuildErr(t, st.Update(ctx, headBuildRow("d1", "main", store.BuildQueued)), store.ErrBuildConflict)
		if err := st.Update(ctx, headBuildRow("p1", "main", store.BuildCancelled)); err != nil {
			t.Fatal(err)
		}
		insertBuilds(t, st, headBuildRow("p2", "main", store.BuildQueued))
		lab := headBuildRow("l1", "main", store.BuildQueued)
		lab.Environment = "lab"
		if err := st.Insert(ctx, lab); err != nil {
			t.Fatalf("app/lab main beside a pending app/prod main: %v", err)
		}
	})
}

func TestStoreFindRequest(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		ctx := context.Background()
		merged := buildRow("a", "app", store.BuildSucceeded, 0)
		merged.MergedIDs = []string{"b", "c"}
		later := buildRow("z", "tool", store.BuildQueued, 5)
		later.MergedIDs = []string{"c"}
		insertBuilds(t, st, merged, later, buildRow("c", "plain", store.BuildQueued, 9))
		for id, want := range map[string]string{"a": "a", "b": "a", "c": "c", "z": "z"} {
			got, err := st.FindRequest(ctx, id)
			if err != nil || got.ID != want {
				t.Errorf("FindRequest(%s) = %s, %v; want %s", id, got.ID, err, want)
			}
		}
		_, err := st.FindRequest(ctx, "nope")
		wantBuildErr(t, err, store.ErrBuildNotFound)
	})
}

func TestStoreFindRequestPrefersTheOldestMergingRow(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		older, newer := buildRow("a", "app", store.BuildFailed, 0), buildRow("b", "tool", store.BuildQueued, 1)
		older.MergedIDs, newer.MergedIDs = []string{"x"}, []string{"x"}
		// Same created_at: ids sort bytewise ("a-2" before "a1"), which a
		// locale collation would reverse.
		tiedA, tiedB := buildRow("a1", "plain", store.BuildFailed, 7), buildRow("a-2", "plain", store.BuildFailed, 7)
		tiedA.MergedIDs, tiedB.MergedIDs = []string{"y"}, []string{"y"}
		insertBuilds(t, st, newer, older, tiedA, tiedB)
		got, err := st.FindRequest(context.Background(), "x")
		if err != nil || got.ID != "a" {
			t.Fatalf("FindRequest(x) = %s, %v; want a", got.ID, err)
		}
		got, err = st.FindRequest(context.Background(), "y")
		if err != nil || got.ID != "a-2" {
			t.Fatalf("FindRequest(y) = %s, %v; want a-2", got.ID, err)
		}
	})
}

func TestStoreListActiveOrder(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		insertBuilds(t, st, buildRow("b", "app", store.BuildQueued, 1), buildRow("a1", "x", store.BuildQueued, 1),
			buildRow("a-2", "tool", store.BuildWaiting, 1), buildRow("c", "plain", store.BuildRunning, 0),
			buildRow("d", "app", store.BuildSucceeded, 0))
		got, err := st.ListActive(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		// "a-2" before "a1": bytewise, where a locale collation reverses them.
		if want := []string{"c", "a-2", "a1", "b"}; !reflect.DeepEqual(buildIDs(got), want) {
			t.Fatalf("ListActive = %v, want %v", buildIDs(got), want)
		}
	})
}

func TestStoreListRecentFinished(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		const perKey = 2
		finished := func(id, image string, sec int) store.ImageBuild {
			b := buildRow(id, image, store.BuildSucceeded, 0)
			at := buildT0.Add(time.Duration(sec) * time.Second)
			b.FinishedAt = &at
			return b
		}
		insertBuilds(t, st, finished("t1", "tool", 1), finished("t3", "tool", 3), finished("t2", "tool", 2),
			finished("a1", "app", 5), finished("a-2", "app", 5), buildRow("aq", "app", store.BuildQueued, 9),
			buildRow("an", "app-b", store.BuildCancelled, 0), finished("ab", "app-b", 1))
		got, err := st.ListRecentFinished(context.Background(), perKey)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"a1", "a-2", "ab", "an", "t3", "t2"}
		if !reflect.DeepEqual(buildIDs(got), want) {
			t.Fatalf("ListRecentFinished = %v, want %v", buildIDs(got), want)
		}
		for i := range 3 {
			insertBuilds(t, st, finished(fmt.Sprintf("x%d", i), "x", i))
		}
		all, err := st.ListRecentFinished(context.Background(), finishedPerKey)
		want = []string{"a1", "a-2", "ab", "an", "t3", "t2", "t1", "x2", "x1", "x0"}
		if err != nil || !reflect.DeepEqual(buildIDs(all), want) {
			t.Fatalf("with a larger limit: %v, %v; want %v", buildIDs(all), err, want)
		}
	})
}

func TestStoreCallsFailOnADoneContext(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		b := buildRow("r1", "app", store.BuildQueued, 0)
		insertBuilds(t, st, b)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		calls := map[string]func() error{
			"Insert":             func() error { return st.Insert(ctx, buildRow("r2", "app", store.BuildQueued, 1)) },
			"Update":             func() error { return st.Update(ctx, b) },
			"FindRequest":        func() error { _, err := st.FindRequest(ctx, "r1"); return err },
			"ListActive":         func() error { _, err := st.ListActive(ctx); return err },
			"ListRecentFinished": func() error { _, err := st.ListRecentFinished(ctx, 1); return err },
			"LastBuilt":          func() error { _, err := st.LastBuilt(ctx, "app", "prod"); return err },
			"FindCancelled":      func() error { _, err := st.FindCancelled(ctx, "app", "prod", buildSHAA); return err },
		}
		for name, call := range calls {
			if err := call(); !errors.Is(err, context.Canceled) {
				t.Errorf("%s = %v, want context.Canceled", name, err)
			}
		}
	})
}

func TestStoreLastBuilt(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		finished := func(id, image string, state store.BuildState, sec int) store.ImageBuild {
			b := buildRow(id, image, state, 0)
			at := buildT0.Add(time.Duration(sec) * time.Second)
			b.FinishedAt = &at
			return b
		}
		insertBuilds(t, st, finished("s1", "app", store.BuildSucceeded, 1),
			finished("p2", "app", store.BuildSuperseded, 2), finished("p-2", "app", store.BuildSuperseded, 2),
			finished("f3", "app", store.BuildFailed, 3), finished("d4", "app", store.BuildDeferred, 4),
			finished("c5", "app", store.BuildCancelled, 5), buildRow("r6", "app", store.BuildRunning, 6),
			finished("t9", "tool", store.BuildSucceeded, 9))
		got, err := st.LastBuilt(context.Background(), "app", "prod")
		if err != nil || got.ID != "p2" {
			t.Fatalf("LastBuilt = %s, %v; want p2 (newest built, then id descending)", got.ID, err)
		}
		_, err = st.LastBuilt(context.Background(), "app", "lab")
		if !errors.Is(err, store.ErrBuildNotFound) {
			t.Fatalf("LastBuilt of an unbuilt key: %v, want ErrNotFound", err)
		}
	})
}

func TestStoreFindCancelled(t *testing.T) {
	eachBuildStore(t, func(t *testing.T, st store.ImageBuilds) {
		cancelled := func(id, sha string, state store.BuildState, sec int) store.ImageBuild {
			b := headBuildRow(id, "main", state)
			b.SHA, b.Ref = sha, sha
			at := buildT0.Add(time.Duration(sec) * time.Second)
			b.FinishedAt = &at
			return b
		}
		lab := cancelled("lab", buildSHAA, store.BuildCancelled, 9)
		lab.Environment = "lab"
		insertBuilds(t, st, cancelled("c1", buildSHAA, store.BuildCancelled, 1),
			cancelled("c2", buildSHAA, store.BuildCancelled, 2), cancelled("c-2", buildSHAA, store.BuildCancelled, 2),
			cancelled("f3", buildSHAA, store.BuildFailed, 3), cancelled("cb", buildSHAB, store.BuildCancelled, 4), lab)
		got, err := st.FindCancelled(context.Background(), "app", "prod", buildSHAA)
		if err != nil || got.ID != "c2" {
			t.Fatalf("FindCancelled = %s, %v; want c2 (newest cancelled of A, then id descending)", got.ID, err)
		}
		_, err = st.FindCancelled(context.Background(), "app", "prod", buildSHAC)
		if !errors.Is(err, store.ErrBuildNotFound) {
			t.Fatalf("FindCancelled of an uncancelled sha: %v, want ErrNotFound", err)
		}
	})
}
