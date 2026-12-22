package pods

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// noPodRun is a run with no live pod.
const noPodRun = "grdn-11-example-impl-opus"

// cachedReader is a reader of runName's pod whose clock the test sets,
// and the label selectors of the pod lists it makes, in order.
func cachedReader(t *testing.T) (r *Reader, now *time.Time, lists *[]string) {
	t.Helper()
	kube := kubefake.NewClientset(pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}))
	lists = &[]string{}
	kube.PrependReactor("list", "pods", func(a k8stesting.Action) (bool, runtime.Object, error) {
		*lists = append(*lists, a.(k8stesting.ListActionImpl).ListOptions.LabelSelector)
		return false, nil, nil
	})
	now = new(time.Time)
	*now = created
	r = reader(kube, nil, &fakeRuns{}, nil)
	r.Now = func() time.Time { return *now }
	return r, now, lists
}

// runPods is r.RunPods of names, failing the test on an error.
func runPods(t *testing.T, r *Reader, names ...string) map[string]string {
	t.Helper()
	got, err := r.RunPods(context.Background(), names)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// TestRunPodsReusesAReadWithinItsTTL: a run read less than RunPodsTTL
// ago, its pod or its having none, is answered without a list; at
// RunPodsTTL it is listed again.
func TestRunPodsReusesAReadWithinItsTTL(t *testing.T) {
	r, now, lists := cachedReader(t)
	want := map[string]string{runName: runPod}
	if got := runPods(t, r, runName, noPodRun); !reflect.DeepEqual(got, want) {
		t.Fatalf("first RunPods = %v, want %v", got, want)
	}
	*now = created.Add(RunPodsTTL - time.Nanosecond)
	if got := runPods(t, r, runName, noPodRun); !reflect.DeepEqual(got, want) {
		t.Fatalf("cached RunPods = %v, want %v", got, want)
	}
	wantLists := []string{"kelos.dev/task in (grdn-11-example-impl-opus,grdn-7-example-impl-opus)"}
	if !reflect.DeepEqual(*lists, wantLists) {
		t.Fatalf("lists %q within the TTL, want %q", *lists, wantLists)
	}
	*now = created.Add(RunPodsTTL)
	if got := runPods(t, r, runName, noPodRun); !reflect.DeepEqual(got, want) {
		t.Fatalf("RunPods at the TTL = %v, want %v", got, want)
	}
	if len(*lists) != 2 || (*lists)[1] != wantLists[0] {
		t.Fatalf("lists %q at the TTL, want the runs listed again", *lists)
	}
}

// TestRunPodsListsOnlyTheRunsNotCached: of runs some read within the
// TTL, only the others are listed (each once), and the answer joins
// both.
func TestRunPodsListsOnlyTheRunsNotCached(t *testing.T) {
	r, _, lists := cachedReader(t)
	runPods(t, r, runName)
	got := runPods(t, r, runName, noPodRun, noPodRun)
	if want := map[string]string{runName: runPod}; !reflect.DeepEqual(got, want) {
		t.Fatalf("RunPods = %v, want %v", got, want)
	}
	want := []string{"kelos.dev/task in (grdn-7-example-impl-opus)", "kelos.dev/task in (grdn-11-example-impl-opus)"}
	if !reflect.DeepEqual(*lists, want) {
		t.Fatalf("lists %q, want %q", *lists, want)
	}
}

// TestRunPodsDoesNotCacheAFailedList: a refused list fails the read and
// leaves nothing cached, so the next read lists again.
func TestRunPodsDoesNotCacheAFailedList(t *testing.T) {
	kube := kubefake.NewClientset(pod(runPod, corev1.PodRunning, map[string]string{RunLabel: runName}))
	calls := 0
	kube.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		calls++
		if calls == 1 {
			return true, nil, errors.New("forbidden")
		}
		return false, nil, nil
	})
	r := reader(kube, nil, &fakeRuns{}, nil)
	r.Now = func() time.Time { return created }
	if got, err := r.RunPods(context.Background(), []string{runName}); err == nil ||
		err.Error() != "pods: list runs' pods: forbidden" || got != nil {
		t.Fatalf("RunPods = %v, %v; want the list's error", got, err)
	}
	if got, want := runPods(t, r, runName), map[string]string{runName: runPod}; !reflect.DeepEqual(got, want) || calls != 2 {
		t.Fatalf("RunPods after a failure = %v with %d lists, want %v and a second list", got, calls, want)
	}
}

// TestRunPodsCacheDropsExpiredRuns: a write drops the runs read
// RunPodsTTL ago or more, so the cache holds only recent reads.
func TestRunPodsCacheDropsExpiredRuns(t *testing.T) {
	r, now, _ := cachedReader(t)
	runPods(t, r, noPodRun)
	*now = created.Add(RunPodsTTL)
	runPods(t, r, runName)
	if _, ok := r.runPods.entries[noPodRun]; ok || len(r.runPods.entries) != 1 {
		t.Fatalf("cache %v, want %s alone", r.runPods.entries, runName)
	}
}

// TestRunPodsListsAgainWhenTheClockStepsBack: a read stamped after now
// (the clock stepped back) is not trusted, so the run is listed again.
func TestRunPodsListsAgainWhenTheClockStepsBack(t *testing.T) {
	r, now, lists := cachedReader(t)
	*now = created.Add(RunPodsTTL)
	runPods(t, r, runName)
	*now = created
	if got, want := runPods(t, r, runName), map[string]string{runName: runPod}; !reflect.DeepEqual(got, want) {
		t.Fatalf("RunPods after the clock stepped back = %v, want %v", got, want)
	}
	want := []string{"kelos.dev/task in (grdn-7-example-impl-opus)", "kelos.dev/task in (grdn-7-example-impl-opus)"}
	if !reflect.DeepEqual(*lists, want) {
		t.Fatalf("lists %q, want %q", *lists, want)
	}
}
