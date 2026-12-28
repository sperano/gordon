package kelostest_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
)

func sessionObj(name string) map[string]any {
	return map[string]any{"metadata": map[string]any{"name": name}, "spec": map[string]any{"worker": map[string]any{}}}
}

func sessionClient(srv *kelostest.Server) *kelos.Client {
	return &kelos.Client{BaseURL: srv.URL, Namespace: ns, HTTP: srv.Client()}
}

// TestSessionLifecycle: a create stores the Session with a UID, a taken
// name is AlreadyExists, a delete with a stale UID is a Conflict, and a
// delete with the right one removes it.
func TestSessionLifecycle(t *testing.T) {
	srv := kelostest.New(ns)
	defer srv.Close()
	c, ctx := sessionClient(srv), context.Background()
	created, err := c.CreateSession(ctx, sessionObj("g"))
	if err != nil || created.Metadata.UID != "session-uid-1" {
		t.Fatalf("create = %+v, %v", created, err)
	}
	if _, err := c.CreateSession(ctx, sessionObj("g")); !kelos.IsAlreadyExists(err) {
		t.Fatalf("second create = %v, want AlreadyExists", err)
	}
	got, err := c.GetSession(ctx, "g")
	if err != nil || got.Metadata.UID != "session-uid-1" {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if err := c.DeleteSession(ctx, "g", "stale"); !kelos.IsConflict(err) {
		t.Fatalf("stale delete = %v, want Conflict", err)
	}
	if err := c.DeleteSession(ctx, "g", "session-uid-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetSession(ctx, "g"); !kelos.IsNotFound(err) {
		t.Fatalf("get after delete = %v, want NotFound", err)
	}
	if d := srv.SessionDeletes(); !slices.Equal(d, []string{"g"}) {
		t.Errorf("deletes = %v", d)
	}
	if n := len(srv.SessionCreates()); n != 2 {
		t.Errorf("creates = %d, want 2", n)
	}
}

// TestHeldSessionDelete: a held delete leaves the Session terminating
// until ReapSession.
func TestHeldSessionDelete(t *testing.T) {
	srv := kelostest.New(ns)
	defer srv.Close()
	srv.HoldSessionDeletes()
	srv.PutSession(sessionObj("g"))
	c, ctx := sessionClient(srv), context.Background()
	s, _, _ := srv.Session("g")
	if err := c.DeleteSession(ctx, "g", s.Metadata.UID); err != nil {
		t.Fatal(err)
	}
	if got, err := c.GetSession(ctx, "g"); err != nil || got.Metadata.DeletionTimestamp == "" {
		t.Fatalf("terminating = %+v, %v", got, err)
	}
	srv.ReapSession("g")
	if _, _, ok := srv.Session("g"); ok {
		t.Fatal("reaped Session still stored")
	}
}

func TestSessionCreateFailures(t *testing.T) {
	srv := kelostest.New(ns)
	defer srv.Close()
	c, ctx := sessionClient(srv), context.Background()
	srv.FailSessionCreates(http.StatusServiceUnavailable, kelostest.DropResponse)
	if _, err := c.CreateSession(ctx, sessionObj("g")); !kelos.IsAmbiguous(err) {
		t.Fatalf("503 = %v, want ambiguous", err)
	}
	if _, _, ok := srv.Session("g"); ok {
		t.Fatal("a refused create stored the Session")
	}
	if _, err := c.CreateSession(ctx, sessionObj("g")); !kelos.IsAmbiguous(err) {
		t.Fatalf("dropped response = %v, want ambiguous", err)
	}
	if _, _, ok := srv.Session("g"); !ok {
		t.Fatal("a dropped response's create was not applied")
	}
}

// TestSessionDryRun: a dry-run create stores nothing and is recorded
// apart from creates; an injected refusal is answered once, then a
// stored name is AlreadyExists.
func TestSessionDryRun(t *testing.T) {
	srv := kelostest.New(ns)
	defer srv.Close()
	c, ctx := sessionClient(srv), context.Background()
	if err := c.DryRunCreateSession(ctx, sessionObj("g")); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := srv.Session("g"); ok || len(srv.SessionCreates()) != 0 || len(srv.SessionDryRuns()) != 1 {
		t.Fatalf("dry run stored %v, creates %d, dry runs %d", ok, len(srv.SessionCreates()), len(srv.SessionDryRuns()))
	}
	srv.FailSessionDryRuns(http.StatusForbidden)
	if err := c.DryRunCreateSession(ctx, sessionObj("g")); !kelos.IsRefused(err) {
		t.Fatalf("injected 403 = %v, want refused", err)
	}
	if _, err := c.CreateSession(ctx, sessionObj("g")); err != nil {
		t.Fatalf("a dry-run refusal reached the create: %v", err)
	}
	if err := c.DryRunCreateSession(ctx, sessionObj("g")); !kelos.IsAlreadyExists(err) {
		t.Fatalf("dry run of a stored name = %v, want AlreadyExists", err)
	}
	if len(srv.SessionDryRuns()) != 3 {
		t.Fatalf("dry runs %d, want 3", len(srv.SessionDryRuns()))
	}
}

// TestSessionCreateNamespace: the client creates in its own namespace
// whatever the object names, and the fake refuses a body naming another.
func TestSessionCreateNamespace(t *testing.T) {
	srv := kelostest.New(ns)
	defer srv.Close()
	c, ctx := sessionClient(srv), context.Background()
	other := map[string]any{"metadata": map[string]any{"name": "h", "namespace": "other"}}
	if _, err := c.CreateSession(ctx, other); err != nil {
		t.Fatal(err)
	}
	creates := srv.SessionCreates()
	if got := creates[len(creates)-1]["metadata"].(map[string]any)["namespace"]; got != ns {
		t.Fatalf("created in namespace %v, want %s", got, ns)
	}
	body := strings.NewReader(`{"metadata":{"name":"i","namespace":"other"}}`)
	resp, err := srv.Client().Post(srv.URL+"/apis/"+kelos.Group+"/"+kelos.Version+"/namespaces/"+ns+"/sessions", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("a body naming another namespace answered %d, want 400", resp.StatusCode)
	}
	if _, _, ok := srv.Session("i"); ok {
		t.Fatal("a body naming another namespace was stored")
	}
}

func TestClaims(t *testing.T) {
	srv := kelostest.New(ns)
	defer srv.Close()
	c, ctx := sessionClient(srv), context.Background()
	srv.PutClaim("workspace-g-0")
	if ok, err := c.ClaimExists(ctx, "workspace-g-0"); !ok || err != nil {
		t.Fatalf("put claim = %v, %v", ok, err)
	}
	srv.RemoveClaim("workspace-g-0")
	if ok, err := c.ClaimExists(ctx, "workspace-g-0"); ok || err != nil {
		t.Fatalf("removed claim = %v, %v", ok, err)
	}
}
