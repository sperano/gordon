package kelos_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
)

const templatesPath = "/api/v1/namespaces/kelos-agents/configmaps/ask-session-templates"

// TestConfigMapData: the ConfigMap is read by name in the client's
// namespace and its data returned as stored.
func TestConfigMapData(t *testing.T) {
	c, got, o := sessionServer(t, http.StatusOK,
		`{"metadata":{"name":"ask-session-templates"},"data":{"session-puckdb":"{\"spec\":{}}"}}`)
	data, err := c.ConfigMapData(context.Background(), "ask-session-templates")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"session-puckdb": `{"spec":{}}`}; !reflect.DeepEqual(data, want) {
		t.Errorf("data %v, want %v", data, want)
	}
	if len(*got) != 1 || (*got)[0].method != http.MethodGet || (*got)[0].path != templatesPath {
		t.Errorf("requests %+v", *got)
	}
	if o.list() != "get-configmap=ok" {
		t.Errorf("observed %s", o.list())
	}
}

// TestConfigMapDataWithoutData: a ConfigMap without data has none.
func TestConfigMapDataWithoutData(t *testing.T) {
	c, _, _ := sessionServer(t, http.StatusOK, `{"metadata":{"name":"ask-session-templates"}}`)
	data, err := c.ConfigMapData(context.Background(), "ask-session-templates")
	if err != nil || data != nil {
		t.Fatalf("data %v, err %v, want none", data, err)
	}
}

// TestConfigMapDataErrors: a missing ConfigMap is NotFound, a refused
// read is refused, and neither returns data.
func TestConfigMapDataErrors(t *testing.T) {
	for _, tc := range []struct {
		status   int
		notFound bool
		observed string
	}{
		{http.StatusNotFound, true, "get-configmap=not_found"},
		{http.StatusForbidden, false, "get-configmap=refused"},
	} {
		c, _, o := sessionServer(t, tc.status, `{}`)
		data, err := c.ConfigMapData(context.Background(), "ask-session-templates")
		if data != nil || err == nil || kelos.IsNotFound(err) != tc.notFound || !kelos.IsRefused(err) {
			t.Errorf("%d: data %v, err %v", tc.status, data, err)
		}
		if o.list() != tc.observed {
			t.Errorf("%d: observed %s", tc.status, o.list())
		}
	}
}
