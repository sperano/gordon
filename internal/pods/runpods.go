package pods

import (
	"context"
	"fmt"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/selection"
)

// RunPodsTTL is how long RunPods reuses a run's pod (or its having none)
// before it lists the run's pods again: every task page load reads the
// pods of its runs not finished, and a pod changes far less often.
const RunPodsTTL = 3 * time.Second

// runPodCache holds RunPods' answers by run name, each with when it was
// read. The zero value is empty and ready.
type runPodCache struct {
	mu      sync.Mutex
	entries map[string]runPodEntry
}

// runPodEntry is a run's pod as read at at; "" for none.
type runPodEntry struct {
	pod string
	at  time.Time
}

// RunPods names the live pod of each of the runs names that has one,
// by run name; a run with several (a retry's next pod while the last
// ends) gets its most recently created. A run read within RunPodsTTL is
// answered from that read; the others' pods are listed at once. A failed
// list is logged, and fails the read, and is not cached.
func (r *Reader) RunPods(ctx context.Context, names []string) (map[string]string, error) {
	now := r.now()
	out, missing := r.runPods.fresh(names, now)
	if len(missing) == 0 {
		return out, nil
	}
	listed, err := r.listRunPods(ctx, missing)
	if err != nil {
		return nil, err
	}
	r.runPods.store(missing, listed, now)
	for n, p := range listed {
		out[n] = p
	}
	return out, nil
}

// now is r.Now's time, or time.Now's.
func (r *Reader) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// fresh answers the names read within RunPodsTTL of now (the pods of
// those that have one) and returns the others, each once.
func (c *runPodCache) fresh(names []string, now time.Time) (map[string]string, []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]string{}
	var missing []string
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		e, ok := c.entries[n]
		switch {
		case !ok || now.Sub(e.at) >= RunPodsTTL || now.Before(e.at):
			missing = append(missing, n)
		case e.pod != "":
			out[n] = e.pod
		}
	}
	return out, missing
}

// store records the pods listed of names at now ("" for a name with
// none), first dropping the entries older than RunPodsTTL, so the cache
// holds only the runs read within it.
func (c *runPodCache) store(names []string, listed map[string]string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for n, e := range c.entries {
		if now.Sub(e.at) >= RunPodsTTL {
			delete(c.entries, n)
		}
	}
	if c.entries == nil {
		c.entries = map[string]runPodEntry{}
	}
	for _, n := range names {
		c.entries[n] = runPodEntry{pod: listed[n], at: now}
	}
}

// listRunPods lists the live pods of the runs names (at least one) and
// names each one's, by run name; a run with several (a retry's next pod
// while the last ends) gets its most recently created. A failed list is
// logged too.
func (r *Reader) listRunPods(ctx context.Context, names []string) (map[string]string, error) {
	out := map[string]string{}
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
