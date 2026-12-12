package pods

import (
	"context"
	"fmt"

	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

// PodMetricsResource is metrics-server's pod usage.
var PodMetricsResource = schema.GroupVersionResource{Group: "metrics.k8s.io", Version: "v1beta1", Resource: "pods"}

// readUsage is each pod's usage in namespace, by pod name: the sum of its
// containers'. A reading whose quantities do not parse is an error.
func readUsage(ctx context.Context, d dynamic.Interface, namespace string) (map[string]Resources, error) {
	list, err := d.Resource(PodMetricsResource).Namespace(namespace).List(ctx, metav1.ListOptions{Limit: MaxPods})
	if err != nil {
		return nil, fmt.Errorf("pods: metrics: %w", err)
	}
	out := make(map[string]Resources, len(list.Items))
	for _, item := range list.Items {
		u, err := podUsage(item)
		if err != nil {
			return nil, fmt.Errorf("pods: metrics of %s: %w", item.GetName(), err)
		}
		out[item.GetName()] = u
	}
	return out, nil
}

// podUsage sums a PodMetrics object's containers' usage.
func podUsage(item unstructured.Unstructured) (Resources, error) {
	containers, _, err := unstructured.NestedSlice(item.Object, "containers")
	if err != nil {
		return Resources{}, err
	}
	var sum Resources
	for _, c := range containers {
		m, ok := c.(map[string]any)
		if !ok {
			return Resources{}, fmt.Errorf("container is %T", c)
		}
		usage, _, err := unstructured.NestedStringMap(m, "usage")
		if err != nil {
			return Resources{}, err
		}
		cpu, err := quantity(usage, "cpu")
		if err != nil {
			return Resources{}, err
		}
		memory, err := quantity(usage, "memory")
		if err != nil {
			return Resources{}, err
		}
		sum = sum.add(Resources{CPUMillis: cpu.MilliValue(), MemoryBytes: memory.Value()})
	}
	return sum, nil
}

// quantity parses usage[key], zero when absent.
func quantity(usage map[string]string, key string) (resource.Quantity, error) {
	v, ok := usage[key]
	if !ok {
		return resource.Quantity{}, nil
	}
	q, err := resource.ParseQuantity(v)
	if err != nil {
		return resource.Quantity{}, fmt.Errorf("%s %q: %w", key, v, err)
	}
	return q, nil
}
