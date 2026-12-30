package kelos_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
)

const podPath = "/api/v1/namespaces/kelos-agents/pods/ask-gordon-0"

func TestGetPod(t *testing.T) {
	c, got, o := sessionServer(t, http.StatusOK,
		`{"metadata":{"name":"ask-gordon-0","uid":"p1","creationTimestamp":"2026-12-30T04:00:00Z"}}`)
	p, err := c.GetPod(context.Background(), "ask-gordon-0")
	if err != nil {
		t.Fatal(err)
	}
	if p.Metadata.UID != "p1" || p.Metadata.CreationTimestamp != "2026-12-30T04:00:00Z" {
		t.Errorf("pod %+v", p)
	}
	if len(*got) != 1 || (*got)[0].method != http.MethodGet || (*got)[0].path != podPath ||
		(*got)[0].auth != "Bearer "+sessionToken {
		t.Errorf("requests %+v", *got)
	}
	if o.list() != "get-pod=ok" {
		t.Errorf("observed %s", o.list())
	}
}

func TestGetPodNotFound(t *testing.T) {
	c, _, o := sessionServer(t, http.StatusNotFound, `{"reason":"NotFound"}`)
	if _, err := c.GetPod(context.Background(), "ask-gordon-0"); !kelos.IsNotFound(err) {
		t.Fatalf("err %v, want NotFound", err)
	}
	if o.list() != "get-pod=not_found" {
		t.Errorf("observed %s", o.list())
	}
}

func TestDeletePod(t *testing.T) {
	c, got, o := sessionServer(t, http.StatusOK, `{"status":"Success"}`)
	if err := c.DeletePod(context.Background(), "ask-gordon-0", "p1"); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "propagationPolicy": "Background",
		"preconditions": map[string]any{"uid": "p1"}}
	if len(*got) != 1 || (*got)[0].method != http.MethodDelete || (*got)[0].path != podPath ||
		!reflect.DeepEqual((*got)[0].body, want) {
		t.Errorf("requests %+v", *got)
	}
	if o.list() != "delete-pod=ok" {
		t.Errorf("observed %s", o.list())
	}
}

func TestDeletePodGoneIsNotFound(t *testing.T) {
	c, _, _ := sessionServer(t, http.StatusNotFound, `{"reason":"NotFound"}`)
	if err := c.DeletePod(context.Background(), "ask-gordon-0", "p1"); !kelos.IsNotFound(err) {
		t.Fatalf("err %v, want a NotFound", err)
	}
}

func TestDeletePodConflict(t *testing.T) {
	c, _, _ := sessionServer(t, http.StatusConflict, `{"reason":"Conflict","message":"Precondition failed"}`)
	if err := c.DeletePod(context.Background(), "ask-gordon-0", "p1"); !kelos.IsConflict(err) {
		t.Fatalf("err %v, want a precondition Conflict", err)
	}
}

func TestDeletePodForbidden(t *testing.T) {
	c, _, o := sessionServer(t, http.StatusForbidden, `{"reason":"Forbidden"}`)
	if err := c.DeletePod(context.Background(), "ask-gordon-0", "p1"); !kelos.IsRefused(err) {
		t.Fatalf("err %v, want refused", err)
	}
	if o.list() != "delete-pod=refused" {
		t.Errorf("observed %s", o.list())
	}
}
