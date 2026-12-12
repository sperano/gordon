package config

import (
	"reflect"
	"testing"
)

func TestLoadWebPodsOffByDefault(t *testing.T) {
	c, err := LoadWeb(envOf(webWithDB(t, nil)))
	if err != nil || c.Pods != nil {
		t.Fatalf("LoadWeb() pods %+v, %v; want off", c.Pods, err)
	}
}

func TestLoadWebReadsPodsInCluster(t *testing.T) {
	c, err := LoadWeb(envOf(webWithDB(t, map[string]string{"GORDON_PODS_NAMESPACE": "agents"})))
	if err != nil {
		t.Fatalf("LoadWeb: %v", err)
	}
	want := &Pods{Namespace: "agents", APIURL: "https://kubernetes.default.svc",
		TokenFile: "/var/run/secrets/kubernetes.io/serviceaccount/token",
		CAFile:    "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"}
	if !reflect.DeepEqual(c.Pods, want) {
		t.Fatalf("pods = %+v; want %+v", c.Pods, want)
	}
}

func TestLoadWebReadsPodsAPIOverrides(t *testing.T) {
	c, err := LoadWeb(envOf(webWithDB(t, map[string]string{"GORDON_PODS_NAMESPACE": "agents",
		"GORDON_KELOS_API_URL": "https://api.example:6443/", "GORDON_KELOS_TOKEN_FILE": "/t",
		"GORDON_KELOS_CA_FILE": "/ca"})))
	if err != nil {
		t.Fatalf("LoadWeb: %v", err)
	}
	want := &Pods{Namespace: "agents", APIURL: "https://api.example:6443", TokenFile: "/t", CAFile: "/ca"}
	if !reflect.DeepEqual(c.Pods, want) {
		t.Fatalf("pods = %+v; want %+v", c.Pods, want)
	}
}

func TestLoadWebRefusesABadPodsSetup(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"no database", map[string]string{"GORDON_PODS_NAMESPACE": "agents"},
			"GORDON_PODS_NAMESPACE needs GORDON_DATABASE_URL_FILE: the pods are served by the web API"},
		{"bad API URL", webWithDB(t, map[string]string{"GORDON_PODS_NAMESPACE": "agents",
			"GORDON_KELOS_API_URL": "api:6443"}), `GORDON_KELOS_API_URL="api:6443": want an http or https URL with a host`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadWeb(envOf(tc.env)); err == nil || err.Error() != tc.want {
				t.Fatalf("LoadWeb() error = %v, want %q", err, tc.want)
			}
		})
	}
}
