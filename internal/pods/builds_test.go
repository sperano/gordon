package pods

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	kubefake "k8s.io/client-go/kubernetes/fake"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// Fabricated build Task names.
const (
	buildTask = "img-example-push-0a1b2c3d4e5f-abc123-01234567"
	fullSHA   = "0a1b2c3d4e5f60718293a4b5c6d7e8f901234567"
)

// fakeBuilds answers BuildsByTask from builds (by Task name), or err;
// asked records each call's names.
type fakeBuilds struct {
	builds map[string]store.ImageBuild
	err    error
	asked  [][]string
}

func (f *fakeBuilds) BuildsByTask(_ context.Context, names []string) (map[string]store.ImageBuild, error) {
	f.asked = append(f.asked, slices.Clone(names))
	if f.err != nil {
		return nil, f.err
	}
	out := map[string]store.ImageBuild{}
	for _, n := range names {
		if b, ok := f.builds[n]; ok {
			out[n] = b
		}
	}
	return out, nil
}

func runningBuild() store.ImageBuild {
	return store.ImageBuild{ID: "b-1", Image: "example", Environment: "production", Ref: "main", SHA: fullSHA,
		Source: store.BuildSourcePush, TaskName: buildTask}
}

// TestDescribeBuild: a build is described by its image, environment,
// ref (and branch when it differs), short commit and source, each left
// out when unset.
func TestDescribeBuild(t *testing.T) {
	for name, c := range map[string]struct {
		build store.ImageBuild
		want  string
	}{
		"every field": {store.ImageBuild{Image: "example", Environment: "production", Ref: "main", Branch: "main",
			SHA: fullSHA, Source: store.BuildSourcePush}, "image build of example for production, main at 0a1b2c3 (push)"},
		"branch other than ref": {store.ImageBuild{Image: "example", Ref: "v1.2.0", Branch: "release", SHA: "0a1b2c3",
			Source: store.BuildSourceAPI}, "image build of example, v1.2.0 (release) at 0a1b2c3 (api)"},
		"branch without ref": {store.ImageBuild{Image: "example", Branch: "release"}, "image build of example, release"},
		"short commit":       {store.ImageBuild{Image: "example", SHA: "0a1b"}, "image build of example at 0a1b"},
		"image alone":        {store.ImageBuild{Image: "example"}, "image build of example"},
	} {
		t.Run(name, func(t *testing.T) {
			want := Description{Kind: KindRun, Text: c.want}
			if got := describeBuild(c.build); got != want {
				t.Fatalf("describeBuild = %+v; want %+v", got, want)
			}
		})
	}
}

// TestReadDescribesAnImageBuild: the pod of a run the store does not
// have but a build's Task is described as the build; a stored run is
// still described by its identity (the builds are not asked for it),
// and one neither knows by its name.
func TestReadDescribesAnImageBuild(t *testing.T) {
	kube := kubefake.NewClientset(
		pod(buildTask+"-abcde", corev1.PodRunning, map[string]string{RunLabel: buildTask}),
		pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}),
		pod(unknownRunPod, corev1.PodRunning, map[string]string{RunLabel: "grdn-8-example-impl-opus"}))
	runs := &fakeRuns{ids: map[string]run.Identity{runName: {Family: run.TaskImplement, Project: "example", GordonTaskID: 7}}}
	builds := &fakeBuilds{builds: map[string]store.ImageBuild{buildTask: runningBuild(),
		runName: {Image: "other", TaskName: runName}}}
	r := reader(kube, metricsClient(t), runs, nil)
	r.Builds = builds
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
	if !reflect.DeepEqual(builds.asked, [][]string{{"grdn-8-example-impl-opus", buildTask}}) {
		t.Fatalf("builds asked for %q; want the two runs not stored", builds.asked)
	}
}

// TestReadSkipsBuildsWhenEveryRunIsStored: the builds are read only for
// a run the store does not have.
func TestReadSkipsBuildsWhenEveryRunIsStored(t *testing.T) {
	kube := kubefake.NewClientset(pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}))
	runs := &fakeRuns{ids: map[string]run.Identity{runName: {Family: run.TaskImplement, Project: "example"}}}
	builds := &fakeBuilds{}
	r := reader(kube, metricsClient(t), runs, nil)
	r.Builds = builds
	if _, err := r.Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(builds.asked) != 0 {
		t.Fatalf("builds asked for %q; want nothing", builds.asked)
	}
}

// TestReadLogsAFailedBuildsRead: the build pod is then described as a
// run by its name, and the page still reads.
func TestReadLogsAFailedBuildsRead(t *testing.T) {
	kube := kubefake.NewClientset(pod(buildTask+"-abcde", corev1.PodRunning, map[string]string{RunLabel: buildTask}))
	var log bytes.Buffer
	r := reader(kube, metricsClient(t), &fakeRuns{}, slog.New(slog.NewTextHandler(&log, nil)))
	r.Builds = &fakeBuilds{err: errors.New("database down")}
	got, err := r.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Description{Kind: KindRun, Text: "run " + buildTask}
	if len(got.Pods) != 1 || got.Pods[0].Description != want {
		t.Fatalf("Read = %+v; want the pod described as %+v", got.Pods, want)
	}
	if !strings.Contains(log.String(), `msg="pod image builds unavailable" err="database down"`) {
		t.Fatalf("log %q; want the failed read", log.String())
	}
}
