package pods

import (
	"context"
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	kubefake "k8s.io/client-go/kubernetes/fake"

	"github.com/sperano/gordon/internal/fonderie"
	"github.com/sperano/gordon/internal/run"
)

// Fabricated build Task names.
const (
	buildTask   = "img-example-push-0a1b2c3d4e5f-abc123-01234567"
	pendingTask = "img-example-push-0a1b2c3d4e5f-def456-89abcdef"
	doneTask    = "img-example-api-0a1b2c3d4e5f-fed654-76543210"
	fullSHA     = "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"
)

// fakeBuilds answers State with snap, counting the reads.
type fakeBuilds struct {
	snap  *fonderie.Snapshot
	reads int
}

func (f *fakeBuilds) State(context.Context) fonderie.State {
	f.reads++
	return fonderie.State{Status: fonderie.Up, Snapshot: f.snap}
}

func buildSnapshot() *fonderie.Snapshot {
	running := fonderie.Build{ID: "b-1", Image: "example", Environment: "production", Ref: "main", SHA: fullSHA,
		Source: "push", TaskName: buildTask}
	return &fonderie.Snapshot{Queues: []fonderie.Queue{{Image: "example", Environment: "production", Running: &running,
		Pending:  []fonderie.Build{{ID: "b-2", Image: "example", Source: "push", TaskName: pendingTask}, {ID: "b-3", Image: "example"}},
		Finished: []fonderie.Build{{ID: "b-0", Image: "example", Source: "api", TaskName: doneTask}}}}}
}

// TestDescribeBuild: a build is described by its image, environment,
// ref (and branch when it differs), short commit and source, each left
// out when unset.
func TestDescribeBuild(t *testing.T) {
	for name, c := range map[string]struct {
		build fonderie.Build
		want  string
	}{
		"every field": {fonderie.Build{Image: "example", Environment: "production", Ref: "main", Branch: "main", SHA: fullSHA, Source: "push"},
			"image build of example for production, main at 0a1b2c3 (push)"},
		"branch other than ref": {fonderie.Build{Image: "example", Ref: "v1.2.0", Branch: "release", SHA: "0a1b2c3", Source: "api"},
			"image build of example, v1.2.0 (release) at 0a1b2c3 (api)"},
		"branch without ref": {fonderie.Build{Image: "example", Branch: "release"}, "image build of example, release"},
		"short commit":       {fonderie.Build{Image: "example", SHA: "0a1b"}, "image build of example at 0a1b"},
		"image alone":        {fonderie.Build{Image: "example"}, "image build of example"},
	} {
		t.Run(name, func(t *testing.T) {
			want := Description{Kind: KindRun, Text: c.want}
			if got := describeBuild(c.build); got != want {
				t.Fatalf("describeBuild = %+v; want %+v", got, want)
			}
		})
	}
}

// TestBuildsByTask: running, pending and finished builds by Task name,
// those without one left out; none without a relay or a snapshot.
func TestBuildsByTask(t *testing.T) {
	snap := buildSnapshot()
	got := buildsByTask(context.Background(), &fakeBuilds{snap: snap})
	q := snap.Queues[0]
	want := map[string]fonderie.Build{buildTask: *q.Running, pendingTask: q.Pending[0], doneTask: q.Finished[0]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildsByTask = %+v; want %+v", got, want)
	}
	if got := buildsByTask(context.Background(), nil); got != nil {
		t.Fatalf("buildsByTask(nil) = %+v; want nil", got)
	}
	if got := buildsByTask(context.Background(), &fakeBuilds{}); got != nil {
		t.Fatalf("buildsByTask without a snapshot = %+v; want nil", got)
	}
}

// TestReadDescribesAnImageBuild: the pod of a run the store does not
// have but fonderie builds is described as the build; a stored run is
// still described by its identity, and one neither knows by its name.
func TestReadDescribesAnImageBuild(t *testing.T) {
	kube := kubefake.NewClientset(
		pod(buildTask+"-abcde", corev1.PodRunning, map[string]string{RunLabel: buildTask}),
		pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}),
		pod(unknownRunPod, corev1.PodRunning, map[string]string{RunLabel: "grdn-8-example-impl-opus"}))
	runs := &fakeRuns{ids: map[string]run.Identity{runName: {Family: run.TaskImplement, Project: "example", GordonTaskID: 7}}}
	snap := buildSnapshot()
	snap.Queues[0].Finished = append(snap.Queues[0].Finished, fonderie.Build{Image: "other", TaskName: runName})
	r := reader(kube, metricsClient(t), runs, nil)
	r.Builds = &fakeBuilds{snap: snap}
	got, err := r.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Description{
		buildTask + "-abcde": {Kind: KindRun, Text: "image build of example for production, main at 0a1b2c3 (push)"},
		runPod:               {Kind: KindRun, Text: "implementation of example task 7", TaskID: 7, Project: "example"},
		unknownRunPod:        {Kind: KindRun, Text: "run grdn-8-example-impl-opus"},
	}
	for _, p := range got.Pods {
		if p.Description != want[p.Name] {
			t.Errorf("%s: description = %+v; want %+v", p.Name, p.Description, want[p.Name])
		}
	}
	if len(got.Pods) != len(want) {
		t.Fatalf("Read = %d pods; want %d", len(got.Pods), len(want))
	}
}

// TestReadSkipsBuildsWhenEveryRunIsStored: fonderie's builds are read
// only for a run the store does not have.
func TestReadSkipsBuildsWhenEveryRunIsStored(t *testing.T) {
	kube := kubefake.NewClientset(pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}))
	runs := &fakeRuns{ids: map[string]run.Identity{runName: {Family: run.TaskImplement, Project: "example"}}}
	builds := &fakeBuilds{snap: buildSnapshot()}
	r := reader(kube, metricsClient(t), runs, nil)
	r.Builds = builds
	if _, err := r.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if builds.reads != 0 {
		t.Fatalf("builds read %d times; want 0", builds.reads)
	}
}
