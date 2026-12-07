package kube

import (
	"context"
	"fmt"
	"io"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// userAgent names Gordon's run event reader in the API server's logs.
const userAgent = "gordon-run-events"

// LogStreamer opens a container's log. PodLogs is the client-go one; a test
// gives its own, since client-go's fake serves a fixed text.
type LogStreamer interface {
	Stream(ctx context.Context, namespace, pod string, opts *corev1.PodLogOptions) (io.ReadCloser, error)
}

// PodLogs streams logs through the pods/log subresource.
type PodLogs struct{ Kube kubernetes.Interface }

// Stream opens the log of pod as opts says.
func (p PodLogs) Stream(ctx context.Context, namespace, pod string, opts *corev1.PodLogOptions) (io.ReadCloser, error) {
	return p.Kube.CoreV1().Pods(namespace).GetLogs(pod, opts).Stream(ctx)
}

// RESTConfig is the configuration of the API server at apiURL, trusting
// caFile ("" keeps the system roots) and authenticated by the token in
// tokenFile ("" for none), which client-go reads again as it rotates.
func RESTConfig(apiURL, tokenFile, caFile string) *rest.Config {
	return &rest.Config{Host: apiURL, BearerTokenFile: tokenFile,
		TLSClientConfig: rest.TLSClientConfig{CAFile: caFile}}
}

// NewClients builds the source's clients from cfg.
func NewClients(cfg *rest.Config) (Clients, error) {
	cfg = rest.CopyConfig(cfg)
	cfg.UserAgent = userAgent
	dyn, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("kube: dynamic client: %w", err)
	}
	kube, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return Clients{}, fmt.Errorf("kube: client: %w", err)
	}
	return Clients{Dynamic: dyn, Kube: kube, Logs: PodLogs{Kube: kube}}, nil
}
