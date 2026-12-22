package asklane

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/outcome"
)

// claimName is the ask Session's workspace claim.
const claimName = "workspace-" + sessionName + "-0"

// template is the ask Session's template: its spec has a number past
// float64's exact range, which must reach the create as written.
const template = `{"labels":{"app.kubernetes.io/name":"ask-session","gordon.spe.quebec/on-demand-session":"no"},` +
	`"spec":{"idlePolicy":{"deleteAfterSeconds":1800},"limit":9007199254740993,"worker":{"type":"claude-code"}}}`

// fakeOnDemand serves the templates ConfigMap and the claim, and
// records the creates.
type fakeOnDemand struct {
	data      map[string]string
	dataErr   error
	claim     bool
	claimErr  error
	createErr error
	reads     []string
	claims    []string
	creates   []map[string]any
}

func (f *fakeOnDemand) ConfigMapData(_ context.Context, name string) (map[string]string, error) {
	f.reads = append(f.reads, name)
	return f.data, f.dataErr
}

func (f *fakeOnDemand) ClaimExists(_ context.Context, name string) (bool, error) {
	f.claims = append(f.claims, name)
	return f.claim, f.claimErr
}

func (f *fakeOnDemand) CreateSession(_ context.Context, obj map[string]any) (kelos.Session, error) {
	f.creates = append(f.creates, obj)
	return kelos.Session{}, f.createErr
}

// onDemandHarness is a harness whose Session is on demand and missing.
func onDemandHarness() (*harness, *fakeOnDemand) {
	h := newHarness(readySession(), &fakeRuntime{})
	h.kelos.getErr = &kelos.Error{Op: "get-session", Status: http.StatusNotFound}
	f := &fakeOnDemand{data: map[string]string{sessionName: template, "session-other": `{"spec":{}}`}}
	h.ex.OnDemand = &OnDemand{Sessions: map[string]bool{sessionName: true}, Kelos: f}
	return h, f
}

func expectHeld(t *testing.T, err error, want string, h *harness, notice string) {
	t.Helper()
	if err == nil || err.Error() != want || outcome.IsPermanent(err) {
		t.Fatalf("err %v, want %q, retried", err, want)
	}
	expectNotices(t, h.store, holdNotice("1", notice))
}

const createdNotice = "The ask is held: Session ask-gordon did not exist: Gordon created it on demand, and the ask " +
	"waits for it to be ready."

// TestOnDemandSessionCreated: a missing on-demand Session is created
// from its template, its spec as written, the template's labels with
// Gordon's own over them, no owner or finalizer; the ask waits for it.
func TestOnDemandSessionCreated(t *testing.T) {
	h, f := onDemandHarness()
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errCreated, LimitSession)
	if !reflect.DeepEqual(f.reads, []string{"ask-session-templates"}) ||
		!reflect.DeepEqual(f.claims, []string{claimName}) {
		t.Errorf("reads %v, claims %v", f.reads, f.claims)
	}
	want := map[string]any{
		"metadata": map[string]any{"name": sessionName, "labels": map[string]string{
			"app.kubernetes.io/name": "ask-session", "gordon.spe.quebec/on-demand-session": "true"}},
		"spec": map[string]any{"idlePolicy": map[string]any{"deleteAfterSeconds": json.Number("1800")},
			"limit": json.Number("9007199254740993"), "worker": map[string]any{"type": "claude-code"}}}
	if len(f.creates) != 1 || !reflect.DeepEqual(f.creates[0], want) {
		t.Fatalf("creates %#v\nwant %#v", f.creates, want)
	}
	expectNotices(t, h.store, holdNotice("1", createdNotice))
	if len(h.dialed) != 0 {
		t.Errorf("dialed %v before the Session is ready", h.dialed)
	}
}

// TestOnDemandTemplateWithoutLabels: Gordon's label is the Session's
// only one when the template has none.
func TestOnDemandTemplateWithoutLabels(t *testing.T) {
	h, f := onDemandHarness()
	f.data[sessionName] = `{"spec":{"worker":{"type":"codex"}}}`
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errCreated, LimitSession)
	labels := f.creates[0]["metadata"].(map[string]any)["labels"]
	if want := map[string]string{OnDemandLabel: "true"}; !reflect.DeepEqual(labels, want) {
		t.Errorf("labels %v, want %v", labels, want)
	}
}

// TestOnDemandSessionCreatedMeanwhile: a create racing another
// (AlreadyExists) waits for that Session like its own.
func TestOnDemandSessionCreatedMeanwhile(t *testing.T) {
	h, f := onDemandHarness()
	f.createErr = &kelos.Error{Op: "create-session", Status: http.StatusConflict, Reason: kelos.ReasonAlreadyExists}
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errCreated, LimitSession)
	expectNotices(t, h.store, holdNotice("1", createdNotice))
}

// TestOnDemandWaitsForTheClaim: while the deleted Session's workspace
// claim is still there, nothing is created and the ask waits.
func TestOnDemandWaitsForTheClaim(t *testing.T) {
	h, f := onDemandHarness()
	f.claim = true
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errClaim, LimitSession)
	if len(f.creates) != 0 {
		t.Errorf("created %v while the claim is there", f.creates)
	}
	expectNotices(t, h.store, holdNotice("1", "The ask is held: Session ask-gordon does not exist: Gordon creates it "+
		"once its previous workspace claim workspace-ask-gordon-0 is gone."))
}

// TestOnDemandTemplateHolds: a template that cannot be read, is missing
// or is malformed holds the ask with a notice (an attempt failed,
// retried), and nothing is created.
func TestOnDemandTemplateHolds(t *testing.T) {
	cases := map[string]struct {
		edit        func(*fakeOnDemand)
		err, notice string
	}{
		"no configmap": {func(f *fakeOnDemand) {
			f.data, f.dataErr = nil, &kelos.Error{Op: "get-configmap", Status: http.StatusNotFound, Message: "gone"}
		}, "reading configmap ask-session-templates: kelos get-configmap: HTTP 404: gone",
			"Gordon could not read ConfigMap ask-session-templates, which holds Session ask-gordon's template " +
				"(kelos get-configmap: HTTP 404: gone)."},
		"forbidden": {func(f *fakeOnDemand) {
			f.data, f.dataErr = nil, &kelos.Error{Op: "get-configmap", Status: http.StatusForbidden, Message: "no"}
		}, "reading configmap ask-session-templates: kelos get-configmap: HTTP 403: no",
			"Gordon could not read ConfigMap ask-session-templates, which holds Session ask-gordon's template " +
				"(kelos get-configmap: HTTP 403: no)."},
		"no key": {func(f *fakeOnDemand) { delete(f.data, sessionName) },
			"configmap ask-session-templates has no template for session ask-gordon",
			"ConfigMap ask-session-templates has no template for Session ask-gordon: Gordon cannot create it on demand."},
		"not json": {func(f *fakeOnDemand) { f.data[sessionName] = "{" },
			"session ask-gordon template: unexpected EOF",
			"Session ask-gordon's template in ConfigMap ask-session-templates is not a JSON object {labels, spec} " +
				"(unexpected EOF): Gordon cannot create it on demand."},
		"trailing content": {func(f *fakeOnDemand) { f.data[sessionName] = template + "}" },
			"session ask-gordon template: content after the JSON object",
			"Session ask-gordon's template in ConfigMap ask-session-templates is not a JSON object {labels, spec} " +
				"(content after the JSON object): Gordon cannot create it on demand."},
		"second object": {func(f *fakeOnDemand) { f.data[sessionName] = template + ` {"spec":{}}` },
			"session ask-gordon template: content after the JSON object",
			"Session ask-gordon's template in ConfigMap ask-session-templates is not a JSON object {labels, spec} " +
				"(content after the JSON object): Gordon cannot create it on demand."},
		"no spec": {func(f *fakeOnDemand) { f.data[sessionName] = `{"labels":{}}` },
			"session ask-gordon template: no spec object",
			"Session ask-gordon's template in ConfigMap ask-session-templates is not a JSON object {labels, spec} " +
				"(no spec object): Gordon cannot create it on demand."},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h, f := onDemandHarness()
			c.edit(f)
			expectHeld(t, h.ex.Execute(context.Background(), askAction(t)), c.err, h, "The ask is held: "+c.notice)
			if len(f.creates) != 0 || len(f.claims) != 0 {
				t.Errorf("creates %v, claims %v", f.creates, f.claims)
			}
		})
	}
}

// TestOnDemandCreateRefused: a create the API server or the admission
// guard refuses holds the ask with its reason (an attempt failed,
// retried).
func TestOnDemandCreateRefused(t *testing.T) {
	h, f := onDemandHarness()
	f.createErr = &kelos.Error{Op: "create-session", Status: http.StatusForbidden, Message: "denied by the guard"}
	expectHeld(t, h.ex.Execute(context.Background(), askAction(t)),
		"creating session ask-gordon: kelos create-session: HTTP 403: denied by the guard", h,
		"The ask is held: Gordon could not create Session ask-gordon on demand (kelos create-session: HTTP 403: "+
			"denied by the guard).")
}

// TestOnDemandTransientFailures: a read or create that failed otherwise
// fails the attempt, retried, without a notice; a Session read that
// failed otherwise than NotFound creates nothing.
func TestOnDemandTransientFailures(t *testing.T) {
	down := &kelos.Error{Op: "x", Status: http.StatusInternalServerError, Message: "down"}
	cases := map[string]struct {
		edit func(*harness, *fakeOnDemand)
		want string
	}{
		"session": {func(h *harness, _ *fakeOnDemand) { h.kelos.getErr = down },
			"kelos x: HTTP 500: down"},
		"configmap": {func(_ *harness, f *fakeOnDemand) { f.data, f.dataErr = nil, down },
			"reading configmap ask-session-templates: kelos x: HTTP 500: down"},
		"claim":  {func(_ *harness, f *fakeOnDemand) { f.claimErr = errDown }, "reading claim workspace-ask-gordon-0: down"},
		"create": {func(_ *harness, f *fakeOnDemand) { f.createErr = down }, "creating session ask-gordon: kelos x: HTTP 500: down"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			h, f := onDemandHarness()
			c.edit(h, f)
			err := h.ex.Execute(context.Background(), askAction(t))
			if err == nil || err.Error() != c.want || outcome.IsPermanent(err) {
				t.Fatalf("err %v, want %q", err, c.want)
			}
			expectNotices(t, h.store)
			if name == "session" && (len(f.reads) != 0 || len(f.claims) != 0 || len(f.creates) != 0) {
				t.Errorf("reads %v, claims %v, creates %v", f.reads, f.claims, f.creates)
			}
		})
	}
}

// TestWarmSessionNotCreated: a missing Session that is not on demand,
// and a chat to a Session of that name, are held as missing: no
// template is read.
func TestWarmSessionNotCreated(t *testing.T) {
	h, f := onDemandHarness()
	h.ex.OnDemand.Sessions = map[string]bool{"session-other": true}
	expectHeld(t, h.ex.Execute(context.Background(), askAction(t)), "session ask-gordon not found", h,
		"The ask is held: Session ask-gordon does not exist.")
	g := globalHarness(readySession(), &fakeRuntime{})
	g.kelos.getErr = h.kelos.getErr
	g.ex.OnDemand = &OnDemand{Sessions: map[string]bool{sessionName: true}, Kelos: f}
	if err := g.ex.Execute(context.Background(), untaskedChat(t)); err == nil ||
		err.Error() != "session ask-gordon not found" {
		t.Fatalf("chat err %v, want the Session not found", err)
	}
	if len(f.reads) != 0 {
		t.Errorf("read templates %v", f.reads)
	}
}

// TestSessionBeingDeleted: an ask to a Session being deleted (Kelos
// deleting an idle on-demand one) waits for it to go, posting nothing.
func TestSessionBeingDeleted(t *testing.T) {
	s := readySession()
	s.Metadata.DeletionTimestamp = "2026-12-17T05:00:00Z"
	h := newHarness(s, &fakeRuntime{})
	expectDeferred(t, h.ex.Execute(context.Background(), askAction(t)), errGoing, LimitSession)
	if len(h.dialed) != 0 {
		t.Errorf("dialed %v", h.dialed)
	}
	expectNotices(t, h.store, holdNotice("1", "The ask is held: Session ask-gordon is being deleted: the ask waits "+
		"for it to go."))
}
