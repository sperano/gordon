// Package pods reads the live pods of the agents' namespace for the web
// app's pods page: what each is for (its run's identity, its Session's
// project), what it asked for, and what metrics-server says it uses.
// It only reads: list on pods, and on metrics.k8s.io pods.
package pods

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
)

// Labels a pod is described by.
const (
	// RunLabel is the Kelos Task name Kelos puts on a Task's pods: the run's name.
	RunLabel = "kelos.dev/task"
	// SessionLabel is the Session name Kelos puts on a Session's pods.
	SessionLabel = "kelos.dev/session"
	// AppLabel names any other pod's application.
	AppLabel = "app.kubernetes.io/name"
)

// MaxPods is the most pods one read lists.
const MaxPods = 500

// liveSelector asks the API server for the pods that have not ended, so
// that ended pods do not use up MaxPods.
var liveSelector = fields.AndSelectors(
	fields.OneTermNotEqualSelector("status.phase", string(corev1.PodSucceeded)),
	fields.OneTermNotEqualSelector("status.phase", string(corev1.PodFailed)),
).String()

// Runs reads the stored identities of runs by name
// (store.Store.RunIdentities) and the titles of tasks by Gordon id
// (store.Store.TaskTitles).
type Runs interface {
	RunIdentities(ctx context.Context, names []string) (map[string]run.Identity, error)
	TaskTitles(ctx context.Context, ids []int64) (map[int64]string, error)
}

// Reader reads Namespace's live pods through Kube, their usage through
// Metrics, and describes them from Runs, Sessions (by Session name) and
// Builds (an image build's run; nil describes it as a run by name).
type Reader struct {
	Kube      kubernetes.Interface
	Metrics   dynamic.Interface
	Namespace string
	Runs      Runs
	Sessions  map[string]Session
	Builds    Builds
	// Log receives a failed metrics read, which the snapshot shows
	// only as Metrics false; nil logs nothing.
	Log *slog.Logger
}

// Pod is a live pod: its status, what its containers request and limit,
// and its Usage (nil without a metrics reading of it).
type Pod struct {
	Name        string
	Phase       string
	Node        string
	Created     time.Time
	Started     *time.Time
	Ready       int
	Containers  int
	Restarts    int
	Requests    Resources
	Limits      Resources
	Usage       *Resources
	Description Description
}

// Resources are CPU in millicores and memory in bytes.
type Resources struct {
	CPUMillis   int64
	MemoryBytes int64
}

// Snapshot is a read of the namespace: its live pods by name, and
// whether metrics-server answered (Metrics; without it no pod has a
// Usage).
type Snapshot struct {
	Namespace string
	Pods      []Pod
	Metrics   bool
	// Truncated is true when the namespace held more than MaxPods pods.
	Truncated bool
}

// Read lists the namespace's live pods (pending, running or unknown:
// not those that ended), describes them and adds their usage. A pod
// list or run lookup failure fails the read, and is logged (the page
// says only that the pods are unavailable); a metrics failure only
// leaves the usage out.
func (r *Reader) Read(ctx context.Context) (Snapshot, error) {
	snap, err := r.read(ctx)
	if err != nil && r.Log != nil {
		r.Log.Warn("pods unavailable", "err", err)
	}
	return snap, err
}

// read is Read without the log.
func (r *Reader) read(ctx context.Context) (Snapshot, error) {
	list, err := r.Kube.CoreV1().Pods(r.Namespace).List(ctx, metav1.ListOptions{Limit: MaxPods, FieldSelector: liveSelector})
	if err != nil {
		return Snapshot{}, fmt.Errorf("pods: list: %w", err)
	}
	snap := Snapshot{Namespace: r.Namespace, Truncated: list.Continue != ""}
	var live []corev1.Pod
	// The selector already leaves ended pods out; a pod that ended between
	// the selection and the answer is still dropped.
	for _, p := range list.Items {
		if p.Status.Phase != corev1.PodSucceeded && p.Status.Phase != corev1.PodFailed {
			live = append(live, p)
		}
	}
	ids, err := r.Runs.RunIdentities(ctx, runNames(live))
	if err != nil {
		return Snapshot{}, fmt.Errorf("pods: runs: %w", err)
	}
	usage, err := readUsage(ctx, r.Metrics, r.Namespace)
	snap.Metrics = err == nil
	if err != nil && r.Log != nil {
		r.Log.Warn("pod metrics unavailable", "err", err)
	}
	builds := r.builds(ctx, live, ids)
	titles := r.titles(ctx, ids)
	for _, p := range live {
		pod := podOf(p)
		pod.Description = r.describe(p, ids, builds, titles)
		if u, ok := usage[p.Name]; ok {
			pod.Usage = &u
		}
		snap.Pods = append(snap.Pods, pod)
	}
	slices.SortFunc(snap.Pods, func(a, b Pod) int { return cmp.Compare(a.Name, b.Name) })
	return snap, nil
}

// RunPods names the live pod of each of the runs names that has one,
// by run name; a run with several (a retry's next pod while the last
// ends) gets its most recently created. A failed list is logged too.
func (r *Reader) RunPods(ctx context.Context, names []string) (map[string]string, error) {
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	req, err := labels.NewRequirement(RunLabel, selection.In, names)
	if err != nil {
		return nil, fmt.Errorf("pods: run selector: %w", err)
	}
	list, err := r.Kube.CoreV1().Pods(r.Namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labels.NewSelector().Add(*req).String(), FieldSelector: liveSelector})
	if err != nil {
		if r.Log != nil {
			r.Log.Warn("run pods unavailable", "err", err)
		}
		return nil, fmt.Errorf("pods: list runs' pods: %w", err)
	}
	created := map[string]metav1.Time{}
	for _, p := range list.Items {
		n := p.Labels[RunLabel]
		if p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed || n == "" {
			continue
		}
		if prev, ok := created[n]; ok && (p.CreationTimestamp.Before(&prev) ||
			p.CreationTimestamp.Equal(&prev) && p.Name < out[n]) {
			continue
		}
		out[n], created[n] = p.Name, p.CreationTimestamp
	}
	return out, nil
}

// runNames are the run names pods carry, each once, sorted.
func runNames(pods []corev1.Pod) []string {
	var names []string
	for _, p := range pods {
		if n := p.Labels[RunLabel]; n != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// builds are the image builds of the runs of pods not stored (an image
// build's is not), by Task name; none without Builds or such a run. A
// failed read is logged and leaves them described as runs by name.
func (r *Reader) builds(ctx context.Context, pods []corev1.Pod, ids map[string]run.Identity) map[string]store.ImageBuild {
	if r.Builds == nil {
		return nil
	}
	var names []string
	for _, n := range runNames(pods) {
		if _, ok := ids[n]; !ok {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return nil
	}
	builds, err := r.Builds.BuildsByTask(ctx, names)
	if err != nil {
		if r.Log != nil {
			r.Log.Warn("pod image builds unavailable", "err", err)
		}
		return nil
	}
	return builds
}

// titles are the titles of the runs' tasks, by Gordon id. A failed
// read is logged and leaves every title out: the descriptions do not
// need them.
func (r *Reader) titles(ctx context.Context, ids map[string]run.Identity) map[int64]string {
	var tasks []int64
	for _, id := range ids {
		if t := id.GordonTaskID; t != 0 && !slices.Contains(tasks, t) {
			tasks = append(tasks, t)
		}
	}
	if len(tasks) == 0 {
		return nil
	}
	slices.Sort(tasks)
	titles, err := r.Runs.TaskTitles(ctx, tasks)
	if err != nil {
		if r.Log != nil {
			r.Log.Warn("pod task titles unavailable", "err", err)
		}
		return nil
	}
	return titles
}

// describe says what p is for: a run's (an image build's when builds
// has its run; titles has its task's title), a Session's or another pod.
func (r *Reader) describe(p corev1.Pod, ids map[string]run.Identity, builds map[string]store.ImageBuild,
	titles map[int64]string) Description {
	if n := p.Labels[RunLabel]; n != "" {
		id, ok := ids[n]
		if b, isBuild := builds[n]; !ok && isBuild {
			return describeBuild(b)
		}
		return describeRun(n, id, ok, titles[id.GordonTaskID])
	}
	if s := p.Labels[SessionLabel]; s != "" {
		return describeSession(s, r.Sessions)
	}
	return describeOther(p.Labels[AppLabel])
}

// podOf is p's status and its containers' requests and limits.
func podOf(p corev1.Pod) Pod {
	out := Pod{Name: p.Name, Phase: string(p.Status.Phase), Node: p.Spec.NodeName,
		Created: p.CreationTimestamp.UTC(), Containers: len(p.Spec.Containers)}
	if p.Status.StartTime != nil {
		t := p.Status.StartTime.UTC()
		out.Started = &t
	}
	for _, c := range p.Status.ContainerStatuses {
		if c.Ready {
			out.Ready++
		}
		out.Restarts += int(c.RestartCount)
	}
	for _, c := range p.Spec.Containers {
		out.Requests = out.Requests.add(resourcesOf(c.Resources.Requests))
		out.Limits = out.Limits.add(resourcesOf(c.Resources.Limits))
	}
	return out
}

// resourcesOf is a resource list's CPU and memory (0 for one unset).
func resourcesOf(l corev1.ResourceList) Resources {
	return Resources{CPUMillis: l.Cpu().MilliValue(), MemoryBytes: l.Memory().Value()}
}

// add is the sum of r and o.
func (r Resources) add(o Resources) Resources {
	return Resources{CPUMillis: r.CPUMillis + o.CPUMillis, MemoryBytes: r.MemoryBytes + o.MemoryBytes}
}

// userAgent names the pods page's reads in the API server's logs.
const userAgent = "gordon-pods"

// New is a Reader of namespace through the API server cfg names.
func New(cfg *rest.Config, namespace string, runs Runs, sessions map[string]Session, log *slog.Logger) (*Reader, error) {
	cfg = rest.CopyConfig(cfg)
	cfg.UserAgent = userAgent
	kube, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("pods: client: %w", err)
	}
	metrics, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("pods: metrics client: %w", err)
	}
	return &Reader{Kube: kube, Metrics: metrics, Namespace: namespace, Runs: runs, Sessions: sessions, Log: log}, nil
}
