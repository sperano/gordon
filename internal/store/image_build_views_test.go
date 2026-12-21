package store_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// viewBuilds inserts, as the owner, a running and a queued build of app,
// a finished one of app and two of tool (the older cancelled), and a
// probe; it returns the web role's store.
func viewBuilds(t *testing.T) (owner, web *store.Store) {
	t.Helper()
	owner, web, _ = webStore(t)
	running := buildRow("b-run", "app", store.BuildRunning, 2)
	running.StartedAt, running.TaskName, running.SHA = new(buildT0.Add(3*time.Second)), "img-app-b-run-0011aabb", buildSHAB
	queued := buildRow("b-queued", "app", store.BuildQueued, 4)
	done := buildRow("b-done", "app", store.BuildSucceeded, 0)
	done.FinishedAt, done.SHA, done.TaskName = new(buildT0.Add(time.Second)), buildSHAA, "img-app-b-done-22ccdd00"
	toolOld := buildRow("t-old", "tool", store.BuildCancelled, 0)
	toolOld.FinishedAt = new(buildT0.Add(time.Second))
	toolNew := buildRow("t-new", "tool", store.BuildFailed, 1)
	toolNew.FinishedAt = new(buildT0.Add(2 * time.Second))
	insertBuilds(t, owner.ImageBuilds(), running, queued, done, toolOld, toolNew)
	if _, err := owner.RecordBuilderProbes(ctx, []store.BuilderProbe{healthyProbe("linux/amd64", amd64Builder, probeBase)}); err != nil {
		t.Fatal(err)
	}
	return owner, web
}

// TestBuildsViewAsTheWebRole: the web role reads the active builds
// oldest first, each key's latest finished ones, and the probes.
func TestBuildsViewAsTheWebRole(t *testing.T) {
	_, web := viewBuilds(t)
	v, err := web.BuildsView(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := buildIDs(v.Active); !slices.Equal(got, []string{"b-run", "b-queued"}) {
		t.Errorf("active %v, want b-run then b-queued", got)
	}
	if got := buildIDs(v.Finished); !slices.Equal(got, []string{"b-done", "t-new"}) {
		t.Errorf("finished %v, want each key's latest: b-done, t-new", got)
	}
	want := []store.BuilderProbe{{Platform: "linux/amd64", Address: amd64Builder, State: "healthy", Workers: 1,
		CheckedAt: probeBase, Since: probeBase}}
	if !reflect.DeepEqual(v.Builders, want) {
		t.Errorf("builders %+v, want %+v", v.Builders, want)
	}
}

// TestBuildsViewEmpty: no build and no probe reads as empty.
func TestBuildsViewEmpty(t *testing.T) {
	_, web, _ := webStore(t)
	v, err := web.BuildsView(ctx, finishedPerKey)
	if err != nil || len(v.Active) != 0 || len(v.Finished) != 0 || len(v.Builders) != 0 || v.Nodes == nil ||
		len(v.Nodes) != 0 {
		t.Fatalf("BuildsView = %+v, %v; want empty", v, err)
	}
}

func TestImageBuildAsTheWebRole(t *testing.T) {
	owner, web := viewBuilds(t)
	head := headBuildRow("push-aaaaaaaaaaaa-e61b11", "main", store.BuildQueued)
	head.MergedIDs = []string{"push-bbbbbbbbbbbb-e61b11"}
	insertBuilds(t, owner.ImageBuilds(), head)
	for id, want := range map[string]string{"b-run": "b-run", "push-bbbbbbbbbbbb-e61b11": "push-aaaaaaaaaaaa-e61b11"} {
		if b, err := web.ImageBuild(ctx, id); err != nil || b.ID != want {
			t.Errorf("ImageBuild(%s) = %s, %v; want %s", id, b.ID, err, want)
		}
	}
	_, err := web.ImageBuild(ctx, "b-none")
	wantBuildErr(t, err, store.ErrBuildNotFound)
}

// TestBuildsOfCommits: a build of one of the commits, and a branch-head
// row that merged a request of one, whatever the commit it builds now;
// not a request id of another commit.
func TestBuildsOfCommits(t *testing.T) {
	owner, web := viewBuilds(t)
	merging := headBuildRow("push-cccccccccccc-e61b11", "main", store.BuildQueued)
	merging.SHA, merging.Ref = buildSHAC, buildSHAC
	merging.MergedIDs = []string{"reconcile-aaaaaaaaaaaa-e61b11"}
	other := headBuildRow("push-cccccccccccc-708c91", "dev", store.BuildQueued)
	other.SHA, other.Ref, other.Environment = buildSHAC, buildSHAC, "lab"
	other.MergedIDs = []string{"push-cccccccccccc-aaaaaa"}
	insertBuilds(t, owner.ImageBuilds(), merging, other)
	got, err := web.BuildsOfCommits(ctx, []string{buildSHAA})
	if err != nil {
		t.Fatal(err)
	}
	if ids := buildIDs(got); !slices.Equal(ids, []string{"b-done", "push-cccccccccccc-e61b11"}) {
		t.Fatalf("builds of A %v, want b-done and the row merging reconcile-aaaa…", ids)
	}
	if got, err := web.BuildsOfCommits(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("builds of no commit = %v, %v; want empty", got, err)
	}
}

func TestBuildsByTask(t *testing.T) {
	_, web := viewBuilds(t)
	got, err := web.BuildsByTask(ctx, []string{"img-app-b-run-0011aabb", "img-app-b-done-22ccdd00", "grdn-1-x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["img-app-b-run-0011aabb"].ID != "b-run" || got["img-app-b-done-22ccdd00"].ID != "b-done" {
		t.Fatalf("BuildsByTask = %v, want b-run and b-done by Task name", got)
	}
	if got, err := web.BuildsByTask(ctx, nil); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("BuildsByTask(none) = %v, %v; want empty", got, err)
	}
}

// insertAttempt stores attempt id of stream uid with body.
func insertAttempt(t *testing.T, dbURL, uid, id, body string) {
	t.Helper()
	storetest.Exec(t, dbURL, `INSERT INTO run_attempts (task_uid, attempt_id, body) VALUES ($1, $2, $3)`, uid, id, body)
}

// TestBuildsViewNodes: a build's node is its newest stream's latest
// scheduled attempt's, by container start (one not started yet first,
// sub-second starts in time order); a build without a stream or a
// scheduled attempt in its newest stream, and a stream of no build in
// the view, are left out.
func TestBuildsViewNodes(t *testing.T) {
	owner, web, dbURL := webStore(t)
	running := buildRow("b-run", "app", store.BuildRunning, 2)
	running.StartedAt, running.TaskName = new(buildT0), "img-app-b-run"
	done := buildRow("b-done", "app", store.BuildSucceeded, 0)
	done.FinishedAt, done.TaskName = new(buildT0.Add(time.Second)), "img-app-b-done"
	unscheduled := buildRow("t-new", "tool", store.BuildFailed, 1)
	unscheduled.FinishedAt, unscheduled.TaskName = new(buildT0.Add(time.Second)), "img-tool-t-new"
	queued := buildRow("b-queued", "app", store.BuildQueued, 4)
	insertBuilds(t, owner.ImageBuilds(), running, done, unscheduled, queued)

	insertNamedStream(t, dbURL, "aa", "img-app-b-run", 0, 1)
	insertAttempt(t, dbURL, "aa", "a1", `{"nodeName":"stale"}`)
	insertNamedStream(t, dbURL, "bb", "img-app-b-run", 0, 2)
	insertAttempt(t, dbURL, "bb", "a1", `{"nodeName":"later","container":{"startedAt":"2026-12-06T12:00:05.5Z"}}`)
	insertAttempt(t, dbURL, "bb", "a2", `{"nodeName":"earlier","container":{"startedAt":"2026-12-06T12:00:05Z"}}`)
	insertAttempt(t, dbURL, "bb", "a3", `{"container":{"state":"waiting"}}`)
	insertNamedStream(t, dbURL, "cc", "img-app-b-done", 0, 3)
	insertAttempt(t, dbURL, "cc", "a1", `{"nodeName":"waiting","container":{"state":"waiting"}}`)
	insertAttempt(t, dbURL, "cc", "a2", `{"nodeName":"started","container":{"startedAt":"2026-12-06T12:00:09Z"}}`)
	insertNamedStream(t, dbURL, "d0", "img-tool-t-new", 0, 3) // older, scheduled: not a fallback
	insertAttempt(t, dbURL, "d0", "a1", `{"nodeName":"old"}`)
	insertNamedStream(t, dbURL, "dd", "img-tool-t-new", 0, 4)
	insertAttempt(t, dbURL, "dd", "a1", `{"nodeName":""}`)
	insertNamedStream(t, dbURL, "ee", "img-gone", 0, 5)
	insertAttempt(t, dbURL, "ee", "a1", `{"nodeName":"gone"}`)
	insertNamedStream(t, dbURL, "ff", "img-app-b-done", 101, 6) // a task's run of the same name
	insertAttempt(t, dbURL, "ff", "a1", `{"nodeName":"run"}`)

	v, err := web.BuildsView(ctx, finishedPerKey)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"img-app-b-run": "later", "img-app-b-done": "waiting"}
	if !reflect.DeepEqual(v.Nodes, want) {
		t.Fatalf("nodes %v, want %v", v.Nodes, want)
	}
}

// TestBuildsViewNodeTieBreaks: of two streams created at once the higher
// task uid is the newest, and of two attempts with the same start (none
// yet) the higher attempt id is the latest.
func TestBuildsViewNodeTieBreaks(t *testing.T) {
	owner, web, dbURL := webStore(t)
	streams := buildRow("b-streams", "app", store.BuildRunning, 1)
	streams.StartedAt, streams.TaskName = new(buildT0), "img-app-b-streams"
	attempts := buildRow("t-attempts", "tool", store.BuildRunning, 1)
	attempts.StartedAt, attempts.TaskName = new(buildT0), "img-tool-t-attempts"
	insertBuilds(t, owner.ImageBuilds(), streams, attempts)

	insertNamedStream(t, dbURL, "b1", "img-app-b-streams", 0, 1)
	insertAttempt(t, dbURL, "b1", "a1", `{"nodeName":"lower-uid"}`)
	insertNamedStream(t, dbURL, "b2", "img-app-b-streams", 0, 1)
	insertAttempt(t, dbURL, "b2", "a1", `{"nodeName":"higher-uid"}`)
	insertNamedStream(t, dbURL, "e1", "img-tool-t-attempts", 0, 1)
	insertAttempt(t, dbURL, "e1", "a1", `{"nodeName":"lower-attempt"}`)
	insertAttempt(t, dbURL, "e1", "a2", `{"nodeName":"higher-attempt"}`)

	v, err := web.BuildsView(ctx, finishedPerKey)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"img-app-b-streams": "higher-uid", "img-tool-t-attempts": "higher-attempt"}
	if !reflect.DeepEqual(v.Nodes, want) {
		t.Fatalf("nodes %v, want %v", v.Nodes, want)
	}
}
