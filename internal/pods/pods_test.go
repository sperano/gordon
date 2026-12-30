package pods

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Fabricated names: the repository is public.
const (
	testNamespace = "agents"
	runName       = "grdn-7-example-impl-opus"
	runPod        = runName + "-abcde"
	sessionPod    = "session-example-0"
	otherPod      = "watcher-1"
	unknownRunPod = "grdn-8-example-impl-opus-fghij"
	unknownPod    = "unknown-1"
	noPhasePod    = "nophase-1"
)

var created = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// fakeRuns answers RunIdentities from ids, recording the names asked,
// and TaskTitles from titles (titlesErr failing it), recording the ids
// asked.
type fakeRuns struct {
	ids        map[string]run.Identity
	err        error
	asked      []string
	titles     map[int64]string
	titlesErr  error
	askedTasks [][]int64
}

func (f *fakeRuns) RunIdentities(_ context.Context, names []string) (map[string]run.Identity, error) {
	f.asked = names
	return f.ids, f.err
}

func (f *fakeRuns) TaskTitles(_ context.Context, ids []int64) (map[int64]string, error) {
	f.askedTasks = append(f.askedTasks, ids)
	return f.titles, f.titlesErr
}

// pod is a fabricated pod with one container per request (cpu, memory).
func pod(name string, phase corev1.PodPhase, labels map[string]string, requests ...[2]string) *corev1.Pod {
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNamespace, Labels: labels,
		CreationTimestamp: metav1.NewTime(created)},
		Spec:   corev1.PodSpec{NodeName: "node-a"},
		Status: corev1.PodStatus{Phase: phase}}
	for i, r := range requests {
		c := corev1.Container{Name: "c" + string(rune('0'+i)), Resources: corev1.ResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(r[0]), corev1.ResourceMemory: resource.MustParse(r[1])},
			Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("8Gi")}}}
		p.Spec.Containers = append(p.Spec.Containers, c)
	}
	return p
}

// podMetrics is a fabricated PodMetrics with one container per usage (cpu, memory).
func podMetrics(name string, usage ...[2]string) *unstructured.Unstructured {
	var containers []any
	for _, u := range usage {
		containers = append(containers, map[string]any{"name": "c", "usage": map[string]any{"cpu": u[0], "memory": u[1]}})
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "metrics.k8s.io/v1beta1", "kind": "PodMetrics",
		"metadata":   map[string]any{"name": name, "namespace": testNamespace},
		"containers": containers,
	}}
}

// metricsClient is a fake dynamic client serving objects as
// metrics.k8s.io pods (the fake would otherwise file a PodMetrics under
// a resource guessed from its kind).
func metricsClient(t *testing.T, objects ...*unstructured.Unstructured) *dynamicfake.FakeDynamicClient {
	t.Helper()
	c := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{PodMetricsResource: "PodMetricsList"})
	for _, o := range objects {
		if err := c.Tracker().Create(PodMetricsResource, o, testNamespace); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func reader(kube *kubefake.Clientset, metrics *dynamicfake.FakeDynamicClient, runs Runs, log *slog.Logger) *Reader {
	return &Reader{Kube: kube, Metrics: metrics, Namespace: testNamespace, Runs: runs,
		Sessions: map[string]Session{"session-example": {Project: "example", Variant: "claude-opus"}}, Log: log}
}

// TestReadDescribesLivePodsWithTheirUsage: the live pods of the
// namespace, by name, each described (run, Session, other) with its
// containers' requests and limits summed and its metrics usage; ended
// pods and other namespaces' are left out, and only the live pods' run
// names are looked up.
func TestReadDescribesLivePodsWithTheirUsage(t *testing.T) {
	started := metav1.NewTime(created.Add(time.Minute))
	rp := pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}, [2]string{"2", "2Gi"}, [2]string{"100m", "64Mi"})
	rp.Status.StartTime = &started
	rp.Status.ContainerStatuses = []corev1.ContainerStatus{{Ready: true, RestartCount: 2}, {Ready: false, RestartCount: 1}}
	kube := kubefake.NewClientset(rp,
		pod(sessionPod, corev1.PodPending, map[string]string{SessionLabel: "session-example"}, [2]string{"1", "1Gi"}),
		pod(otherPod, corev1.PodRunning, map[string]string{AppLabel: "watcher"}),
		pod(unknownPod, corev1.PodUnknown, nil),
		pod(noPhasePod, "", nil),
		pod("ended", corev1.PodSucceeded, map[string]string{RunLabel: "grdn-9-example-impl-opus"}),
		pod("failed", corev1.PodFailed, nil),
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "elsewhere", Namespace: "other"}})
	metrics := metricsClient(t, podMetrics(runPod, [2]string{"1500m", "200Mi"}, [2]string{"250000n", "1Mi"}),
		podMetrics(otherPod, [2]string{"4m", "32Mi"}))
	runs := &fakeRuns{ids: map[string]run.Identity{runName: {Family: run.TaskImplement, Project: "example",
		Variant: "claude-opus", GordonTaskID: 7}}, titles: map[int64]string{7: "Fix the problem X"}}

	snap, err := reader(kube, metrics, runs, nil).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	startedAt := started.UTC()
	want := Snapshot{Namespace: testNamespace, Metrics: true, Pods: []Pod{
		{Name: runPod, Phase: "Running", Node: "node-a", Created: created, Started: &startedAt, Ready: 1, Containers: 2, Restarts: 3,
			Requests: Resources{CPUMillis: 2100, MemoryBytes: 2<<30 + 64<<20},
			Limits:   Resources{MemoryBytes: 16 << 30},
			Usage:    &Resources{CPUMillis: 1501, MemoryBytes: 201 << 20},
			Description: Description{Kind: KindRun, Text: "implementation of example task 7 with claude-opus",
				Detail: `implementation of example task "Fix the problem X" with claude-opus`, TaskID: 7, Project: "example", Agent: "claude-opus"}},
		{Name: noPhasePod, Node: "node-a", Created: created, Description: Description{Kind: KindOther}},
		{Name: sessionPod, Phase: "Pending", Node: "node-a", Created: created, Containers: 1,
			Requests:    Resources{CPUMillis: 1000, MemoryBytes: 1 << 30},
			Limits:      Resources{MemoryBytes: 8 << 30},
			Description: Description{Kind: KindSession, Text: "example chat bot with claude-opus", Project: "example", Agent: "claude-opus"}},
		{Name: unknownPod, Phase: "Unknown", Node: "node-a", Created: created, Description: Description{Kind: KindOther}},
		{Name: otherPod, Phase: "Running", Node: "node-a", Created: created,
			Usage:       &Resources{CPUMillis: 4, MemoryBytes: 32 << 20},
			Description: Description{Kind: KindOther, Text: "watcher"}},
	}}
	if !reflect.DeepEqual(snap, want) {
		t.Fatalf("Read =\n%+v\nwant\n%+v", snap, want)
	}
	if !reflect.DeepEqual(runs.asked, []string{runName}) {
		t.Fatalf("run names asked = %v; want [%s]", runs.asked, runName)
	}
	if !reflect.DeepEqual(runs.askedTasks, [][]int64{{7}}) {
		t.Fatalf("task titles asked = %v; want [[7]]", runs.askedTasks)
	}
}

// TestReadAsksEachTaskTitleOnceSorted: the runs' tasks are asked for
// once each, sorted; a run without a Gordon task asks for none.
func TestReadAsksEachTaskTitleOnceSorted(t *testing.T) {
	kube := kubefake.NewClientset(
		pod("grdn-9-a-x", corev1.PodRunning, map[string]string{RunLabel: "grdn-9-a"}),
		pod("grdn-9-b-x", corev1.PodRunning, map[string]string{RunLabel: "grdn-9-b"}),
		pod("grdn-3-a-x", corev1.PodRunning, map[string]string{RunLabel: "grdn-3-a"}),
		pod("vik-4-a-x", corev1.PodRunning, map[string]string{RunLabel: "vik-4-a"}))
	runs := &fakeRuns{ids: map[string]run.Identity{
		"grdn-9-a": {Family: run.TaskImplement, Project: "example", GordonTaskID: 9},
		"grdn-9-b": {Family: run.TaskFollowUp, Project: "example", GordonTaskID: 9},
		"grdn-3-a": {Family: run.TaskImplement, Project: "example", GordonTaskID: 3},
		"vik-4-a":  {Family: run.TaskImplement, Project: "example", TaskID: 4},
	}}
	if _, err := reader(kube, metricsClient(t), runs, nil).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(runs.askedTasks, [][]int64{{3, 9}}) {
		t.Fatalf("task titles asked = %v; want [[3 9]]", runs.askedTasks)
	}
}

// TestReadWithoutTasksAsksNoTitle: no run with a Gordon task asks for
// no title.
func TestReadWithoutTasksAsksNoTitle(t *testing.T) {
	kube := kubefake.NewClientset(pod("vik-4-a-x", corev1.PodRunning, map[string]string{RunLabel: "vik-4-a"}))
	runs := &fakeRuns{ids: map[string]run.Identity{"vik-4-a": {Family: run.TaskImplement, Project: "example", TaskID: 4}}}
	if _, err := reader(kube, metricsClient(t), runs, nil).Read(context.Background()); err != nil {
		t.Fatal(err)
	}
	if runs.askedTasks != nil {
		t.Fatalf("task titles asked = %v; want none", runs.askedTasks)
	}
}

// TestReadWithoutTitlesLogsAndLeavesDetailOut: a failed title read is
// logged and leaves every Detail out, not an error.
func TestReadWithoutTitlesLogsAndLeavesDetailOut(t *testing.T) {
	kube := kubefake.NewClientset(pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}))
	runs := &fakeRuns{ids: map[string]run.Identity{runName: {Family: run.TaskImplement, Project: "example", GordonTaskID: 7}},
		titles: map[int64]string{7: "ignored"}, titlesErr: errors.New("db down")}
	var logs bytes.Buffer
	snap, err := reader(kube, metricsClient(t), runs, slog.New(slog.NewTextHandler(&logs, nil))).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Description{Kind: KindRun, Text: "implementation of example task 7", TaskID: 7, Project: "example"}
	if len(snap.Pods) != 1 || snap.Pods[0].Description != want {
		t.Fatalf("Read = %+v; want one pod described %+v", snap.Pods, want)
	}
	if !strings.Contains(logs.String(), `msg="pod task titles unavailable" err="db down"`) {
		t.Fatalf("log = %q; want the failed title read", logs.String())
	}
}

// TestReadWithoutMetricsLogsAndLeavesUsageOut: metrics-server failing
// leaves every usage out (Metrics false) and is logged, not an error.
func TestReadWithoutMetricsLogsAndLeavesUsageOut(t *testing.T) {
	kube := kubefake.NewClientset(pod(otherPod, corev1.PodRunning, nil))
	metrics := metricsClient(t, podMetrics(otherPod, [2]string{"4m", "32Mi"}))
	metrics.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("no metrics")
	})
	var logs bytes.Buffer
	snap, err := reader(kube, metrics, &fakeRuns{}, slog.New(slog.NewTextHandler(&logs, nil))).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Metrics || len(snap.Pods) != 1 || snap.Pods[0].Usage != nil {
		t.Fatalf("Read = %+v; want one pod, no usage, Metrics false", snap)
	}
	if !strings.Contains(logs.String(), `msg="pod metrics unavailable" err="pods: metrics: no metrics"`) {
		t.Fatalf("log = %q; want the metrics failure", logs.String())
	}
}

// TestReadRefusesBadMetrics: a usage quantity that does not parse is a
// failed metrics read, so no pod shows a usage.
func TestReadRefusesBadMetrics(t *testing.T) {
	kube := kubefake.NewClientset(pod(otherPod, corev1.PodRunning, nil))
	metrics := metricsClient(t, podMetrics(otherPod, [2]string{"lots", "32Mi"}))
	snap, err := reader(kube, metrics, &fakeRuns{}, nil).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Metrics || snap.Pods[0].Usage != nil {
		t.Fatalf("Read = %+v; want no usage, Metrics false", snap)
	}
}

// TestReadFailures: a failed pod list or run lookup fails the read, and
// is logged.
func TestReadFailures(t *testing.T) {
	kube := kubefake.NewClientset(pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}))
	_, err := reader(kube, metricsClient(t), &fakeRuns{err: errors.New("db down")}, nil).Read(context.Background())
	if err == nil || err.Error() != "pods: runs: db down" {
		t.Fatalf("Read with a failing store = %v; want pods: runs: db down", err)
	}
	kube.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("forbidden")
	})
	var logs bytes.Buffer
	_, err = reader(kube, metricsClient(t), &fakeRuns{}, slog.New(slog.NewTextHandler(&logs, nil))).Read(context.Background())
	if err == nil || err.Error() != "pods: list: forbidden" {
		t.Fatalf("Read with a failing list = %v; want pods: list: forbidden", err)
	}
	if !strings.Contains(logs.String(), `msg="pods unavailable" err="pods: list: forbidden"`) {
		t.Fatalf("log = %q; want the failed read", logs.String())
	}
}

// TestReadDescribesAnUnknownRunByName: a run pod whose run the store
// does not have is named, not dropped.
func TestReadDescribesAnUnknownRunByName(t *testing.T) {
	kube := kubefake.NewClientset(pod(unknownRunPod, corev1.PodRunning, map[string]string{RunLabel: "grdn-8-example-impl-opus"}))
	snap, err := reader(kube, metricsClient(t), &fakeRuns{ids: map[string]run.Identity{}}, nil).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := Description{Kind: KindRun, Text: "run grdn-8-example-impl-opus"}
	if snap.Pods[0].Description != want {
		t.Fatalf("description = %+v; want %+v", snap.Pods[0].Description, want)
	}
}

// TestSessionsOf: every project's ask and fan-out Sessions, by name.
func TestSessionsOf(t *testing.T) {
	got := SessionsOf([]profile.Project{
		{Name: "a", AskSession: &profile.AskSession{Name: "session-a", Variant: "claude-opus"},
			FanOutSessions: []profile.AskSession{{Name: "session-a-codex", Variant: "codex-sol"}}},
		{Name: "b"},
	}, nil)
	want := map[string]Session{"session-a": {Project: "a", Variant: "claude-opus"},
		"session-a-codex": {Project: "a", Variant: "codex-sol"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SessionsOf = %+v; want %+v", got, want)
	}
}

// TestSessionsOfGlobal: the global chat's Session is named too, as global.
func TestSessionsOfGlobal(t *testing.T) {
	g := &profile.GlobalSession{AskSession: profile.AskSession{Name: "global-chat", Variant: "claude-opus"}}
	got := SessionsOf([]profile.Project{{Name: "b"}}, g)
	want := map[string]Session{"global-chat": {Global: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SessionsOf = %+v; want %+v", got, want)
	}
}

// TestReadMarksATruncatedList: a pod list with more pages (a continue
// token) is marked truncated, and asks at most MaxPods pods, ended ones
// left out by the API server so they do not use up the limit.
func TestReadMarksATruncatedList(t *testing.T) {
	kube := kubefake.NewClientset()
	var opts metav1.ListOptions
	kube.PrependReactor("list", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		opts = a.(k8stesting.ListActionImpl).ListOptions
		return true, &corev1.PodList{ListMeta: metav1.ListMeta{Continue: "next"}}, nil
	})
	snap, err := reader(kube, metricsClient(t), &fakeRuns{}, nil).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	const wantSelector = "status.phase!=Succeeded,status.phase!=Failed"
	if !snap.Truncated || opts.Limit != MaxPods || opts.FieldSelector != wantSelector {
		t.Fatalf("Read = %+v with limit %d, selector %q; want truncated, limit %d, selector %q",
			snap, opts.Limit, opts.FieldSelector, MaxPods, wantSelector)
	}
}

// TestRunPodsNamesEachRunsLivePod: each asked run's live pod, its most
// recently created when it has several (the name breaking a tie); ended
// pods, and pods of runs not asked, are left out; the list asks the API
// server for the runs' live pods alone.
func TestRunPodsNamesEachRunsLivePod(t *testing.T) {
	later := pod(runName+"-later", corev1.PodPending, map[string]string{RunLabel: runName})
	later.CreationTimestamp = metav1.NewTime(created.Add(time.Minute))
	failed := pod("grdn-8-failed", corev1.PodFailed, map[string]string{RunLabel: "grdn-8"})
	failed.CreationTimestamp = metav1.NewTime(created.Add(time.Hour))
	kube := kubefake.NewClientset(
		pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}),
		later,
		pod("grdn-8-a", corev1.PodRunning, map[string]string{RunLabel: "grdn-8"}),
		pod("grdn-8-b", corev1.PodRunning, map[string]string{RunLabel: "grdn-8"}),
		failed,
		pod("grdn-9-done", corev1.PodSucceeded, map[string]string{RunLabel: "grdn-9"}),
		pod("grdn-10-x", corev1.PodRunning, map[string]string{RunLabel: "grdn-10"}))
	var opts metav1.ListOptions
	kube.PrependReactor("list", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		opts = a.(k8stesting.ListActionImpl).ListOptions
		return false, nil, nil
	})
	got, err := reader(kube, nil, &fakeRuns{}, nil).RunPods(context.Background(),
		[]string{runName, "grdn-8", "grdn-9"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{runName: runName + "-later", "grdn-8": "grdn-8-b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("RunPods = %v, want %v", got, want)
	}
	const wantLabels = "kelos.dev/task in (grdn-7-example-impl-opus,grdn-8,grdn-9)"
	if opts.LabelSelector != wantLabels || opts.FieldSelector != "status.phase!=Succeeded,status.phase!=Failed" {
		t.Fatalf("list selectors %q, %q; want %q and the live pods'", opts.LabelSelector, opts.FieldSelector, wantLabels)
	}
}

// TestRunPodsOfNoRunListsNothing: no run names, no list.
func TestRunPodsOfNoRunListsNothing(t *testing.T) {
	kube := kubefake.NewClientset()
	got, err := reader(kube, nil, &fakeRuns{}, nil).RunPods(context.Background(), nil)
	if err != nil || len(got) != 0 || len(kube.Actions()) != 0 {
		t.Fatalf("RunPods(nil) = %v, %v with %d calls; want empty and none", got, err, len(kube.Actions()))
	}
}

// TestRunPodsFailsWithTheList: a refused list is the read's error.
func TestRunPodsFailsWithTheList(t *testing.T) {
	kube := kubefake.NewClientset()
	kube.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("forbidden")
	})
	got, err := reader(kube, nil, &fakeRuns{}, nil).RunPods(context.Background(), []string{runName})
	if err == nil || err.Error() != "pods: list runs' pods: forbidden" || got != nil {
		t.Fatalf("RunPods = %v, %v; want the list's error", got, err)
	}
}
