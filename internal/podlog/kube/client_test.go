package kube

import (
	"context"
	"io"
	"testing"

	corev1 "k8s.io/api/core/v1"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

// TestPodLogsStream proves the production streamer only gets the pods/log
// subresource, with the options it was given.
func TestPodLogsStream(t *testing.T) {
	t.Parallel()
	kube := kubefake.NewClientset()
	opts := &corev1.PodLogOptions{Container: AgentContainer, Timestamps: true}
	body, err := PodLogs{Kube: kube}.Stream(context.Background(), testNamespace, podName, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	if data, err := io.ReadAll(body); err != nil || len(data) == 0 {
		t.Fatalf("read %q, %v", data, err)
	}
	actions := kube.Actions()
	if len(actions) != 1 {
		t.Fatalf("actions = %+v", actions)
	}
	a := actions[0].(k8stesting.GenericAction)
	if a.GetVerb() != "get" || a.GetResource().Resource != "pods" || a.GetSubresource() != "log" || a.GetNamespace() != testNamespace || a.GetValue() != opts {
		t.Errorf("action = %+v", a)
	}
}

func TestRESTConfig(t *testing.T) {
	t.Parallel()
	cfg := RESTConfig("https://kubernetes.default.svc", "/run/token", "/run/ca.crt")
	if cfg.Host != "https://kubernetes.default.svc" || cfg.BearerTokenFile != "/run/token" || cfg.CAFile != "/run/ca.crt" {
		t.Errorf("config = host %q, token file %q, CA file %q", cfg.Host, cfg.BearerTokenFile, cfg.CAFile)
	}
	if cfg.BearerToken != "" {
		t.Errorf("bearer token %q: the file must be read for each request, as it rotates", cfg.BearerToken)
	}
}

func TestNewClientsKeepsItsConfig(t *testing.T) {
	t.Parallel()
	cfg := RESTConfig("https://cluster.example.com", "", "")
	clients, err := NewClients(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UserAgent != "" {
		t.Error("NewClients changed the configuration it was given")
	}
	if clients.Dynamic == nil || clients.Kube == nil || clients.Logs == nil {
		t.Errorf("clients = %+v", clients)
	}
}
