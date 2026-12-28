package kelos_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
)

const sessionsPath = "/apis/kelos.dev/v1alpha2/namespaces/kelos-agents/sessions"

// TestCreateSession: the object is posted whole, with the client's
// namespace, kind and API version set over the template's.
func TestCreateSession(t *testing.T) {
	c, got, o := sessionServer(t, http.StatusCreated, `{"metadata":{"name":"global-chat","uid":"u1"}}`)
	obj := map[string]any{"kind": "Other", "metadata": map[string]any{"name": "global-chat", "namespace": "elsewhere",
		"labels": map[string]any{"a": "b"}}, "spec": map[string]any{"worker": map[string]any{"type": "codex"}}}
	s, err := c.CreateSession(context.Background(), obj)
	if err != nil {
		t.Fatal(err)
	}
	if s.Metadata.UID != "u1" {
		t.Errorf("created %+v", s)
	}
	want := map[string]any{"apiVersion": "kelos.dev/v1alpha2", "kind": "Session",
		"metadata": map[string]any{"name": "global-chat", "namespace": "kelos-agents", "labels": map[string]any{"a": "b"}},
		"spec":     map[string]any{"worker": map[string]any{"type": "codex"}}}
	if len(*got) != 1 || (*got)[0].method != http.MethodPost || (*got)[0].path != sessionsPath ||
		!reflect.DeepEqual((*got)[0].body, want) {
		t.Errorf("requests %+v", *got)
	}
	if meta := obj["metadata"].(map[string]any); meta["namespace"] != "elsewhere" {
		t.Errorf("the caller's object was changed: %v", obj)
	}
	if o.list() != "create-session=ok" {
		t.Errorf("observed %s", o.list())
	}
}

func TestCreateSessionAlreadyExists(t *testing.T) {
	c, _, o := sessionServer(t, http.StatusConflict, `{"reason":"AlreadyExists","message":"taken"}`)
	if _, err := c.CreateSession(context.Background(), map[string]any{}); !kelos.IsAlreadyExists(err) {
		t.Fatalf("err %v, want AlreadyExists", err)
	}
	if o.list() != "create-session=refused" {
		t.Errorf("observed %s", o.list())
	}
}

// TestDryRunCreateSession: the dry run posts the same object as a
// create, with dryRun=All, and is observed as its own operation.
func TestDryRunCreateSession(t *testing.T) {
	c, got, o := sessionServer(t, http.StatusCreated, `{"metadata":{"name":"global-chat"}}`)
	obj := map[string]any{"metadata": map[string]any{"name": "global-chat"}, "spec": map[string]any{"suspend": false}}
	if err := c.DryRunCreateSession(context.Background(), obj); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"apiVersion": "kelos.dev/v1alpha2", "kind": "Session",
		"metadata": map[string]any{"name": "global-chat", "namespace": "kelos-agents"},
		"spec":     map[string]any{"suspend": false}}
	if len(*got) != 1 || (*got)[0].method != http.MethodPost || (*got)[0].path != sessionsPath ||
		(*got)[0].query != "dryRun=All" || !reflect.DeepEqual((*got)[0].body, want) {
		t.Errorf("requests %+v", *got)
	}
	if o.list() != "dry-run-create-session=ok" {
		t.Errorf("observed %s", o.list())
	}
}

// TestDryRunCreateSessionRefused: an admission denial is a refusal.
func TestDryRunCreateSessionRefused(t *testing.T) {
	c, _, o := sessionServer(t, http.StatusForbidden, `{"reason":"Forbidden","message":"denied request"}`)
	err := c.DryRunCreateSession(context.Background(), map[string]any{})
	if !kelos.IsRefused(err) || err.Error() != "kelos dry-run-create-session: HTTP 403 Forbidden: denied request" {
		t.Fatalf("err %v, want the refusal", err)
	}
	if o.list() != "dry-run-create-session=refused" {
		t.Errorf("observed %s", o.list())
	}
}

// TestDeleteSession: a delete carries the UID precondition and
// background propagation.
func TestDeleteSession(t *testing.T) {
	c, got, o := sessionServer(t, http.StatusOK, `{"status":"Success"}`)
	if err := c.DeleteSession(context.Background(), "ask-gordon", "u1"); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "propagationPolicy": "Background",
		"preconditions": map[string]any{"uid": "u1"}}
	if len(*got) != 1 || (*got)[0].method != http.MethodDelete || (*got)[0].path != sessionPath ||
		!reflect.DeepEqual((*got)[0].body, want) {
		t.Errorf("requests %+v", *got)
	}
	if o.list() != "delete-session=ok" {
		t.Errorf("observed %s", o.list())
	}
}

func TestDeleteSessionGoneIsNoError(t *testing.T) {
	c, _, _ := sessionServer(t, http.StatusNotFound, `{"reason":"NotFound"}`)
	if err := c.DeleteSession(context.Background(), "ask-gordon", "u1"); err != nil {
		t.Fatalf("err %v, want none", err)
	}
}

func TestDeleteSessionConflict(t *testing.T) {
	c, _, _ := sessionServer(t, http.StatusConflict, `{"reason":"Conflict","message":"Precondition failed"}`)
	if err := c.DeleteSession(context.Background(), "ask-gordon", "u1"); !kelos.IsConflict(err) || kelos.IsAlreadyExists(err) {
		t.Fatalf("err %v, want a precondition Conflict", err)
	}
}

func TestClaimExists(t *testing.T) {
	for _, tc := range []struct {
		status   int
		want     bool
		wantErr  bool
		observed string
	}{
		{http.StatusOK, true, false, "get-claim=ok"},
		{http.StatusNotFound, false, false, "get-claim=not_found"},
		{http.StatusForbidden, false, true, "get-claim=refused"},
	} {
		c, got, o := sessionServer(t, tc.status, `{}`)
		ok, err := c.ClaimExists(context.Background(), "workspace-global-chat-0")
		if ok != tc.want || (err != nil) != tc.wantErr {
			t.Errorf("%d: ClaimExists = %v, %v", tc.status, ok, err)
		}
		if len(*got) != 1 || (*got)[0].path != "/api/v1/namespaces/kelos-agents/persistentvolumeclaims/workspace-global-chat-0" {
			t.Errorf("%d: requests %+v", tc.status, *got)
		}
		if o.list() != tc.observed {
			t.Errorf("%d: observed %s", tc.status, o.list())
		}
	}
}

func TestSessionDeletionTimestamp(t *testing.T) {
	c, _, _ := sessionServer(t, http.StatusOK, `{"metadata":{"name":"g","deletionTimestamp":"2026-01-01T00:00:00Z"}}`)
	s, err := c.GetSession(context.Background(), "g")
	if err != nil || s.Metadata.DeletionTimestamp != "2026-01-01T00:00:00Z" {
		t.Fatalf("session %+v, %v", s, err)
	}
}
