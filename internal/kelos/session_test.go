package kelos_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/kelos"
)

// sessionRequest is one request the fake API server got.
type sessionRequest struct {
	method, path, query, contentType, auth string
	body                                   map[string]any
}

// sessionToken is the bearer token the Session tests' client reads.
const sessionToken = "s3ssion-token"

// sessionServer answers every request with status and body, and records
// what it got; the client sends sessionToken.
func sessionServer(t *testing.T, status int, body string) (*kelos.Client, *[]sessionRequest, *observed) {
	t.Helper()
	var got []sessionRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		req := sessionRequest{method: r.Method, path: r.URL.Path, query: r.URL.RawQuery, contentType: r.Header.Get("Content-Type"),
			auth: r.Header.Get("Authorization")}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &req.body); err != nil {
				t.Error(err)
			}
		}
		got = append(got, req)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte(sessionToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	o := &observed{}
	return &kelos.Client{BaseURL: srv.URL, Namespace: ns, HTTP: srv.Client(), TokenFile: token, Observe: o.observe},
		&got, o
}

const sessionPath = "/apis/kelos.dev/v1alpha2/namespaces/kelos-agents/sessions/ask-gordon"

func TestGetSession(t *testing.T) {
	c, got, o := sessionServer(t, http.StatusOK, `{"metadata":{"name":"ask-gordon","resourceVersion":"42",
		"annotations":{"kelos.dev/session-idle-resume-request":"r1"}},"spec":{"suspend":false},
		"status":{"phase":"Ready","podName":"ask-gordon-0","conditions":[{"type":"Ready","status":"True"}]}}`)
	s, err := c.GetSession(context.Background(), "ask-gordon")
	if err != nil {
		t.Fatal(err)
	}
	if s.Metadata.ResourceVersion != "42" || s.Status.Phase != kelos.SessionReady || s.Status.PodName != "ask-gordon-0" ||
		s.ResumeRequest() != "r1" || s.ResumeAcknowledged() || s.SuspendedBySpec() || s.IdleSuspended() {
		t.Errorf("session %+v", s)
	}
	if len(*got) != 1 || (*got)[0].method != http.MethodGet || (*got)[0].path != sessionPath ||
		(*got)[0].auth != "Bearer "+sessionToken {
		t.Errorf("requests %+v", *got)
	}
	if o.list() != "get-session=ok" {
		t.Errorf("observed %s", o.list())
	}
}

func TestGetSessionNotFound(t *testing.T) {
	c, _, o := sessionServer(t, http.StatusNotFound, `{"reason":"NotFound","message":"sessions \"x\" not found"}`)
	if _, err := c.GetSession(context.Background(), "x"); !kelos.IsNotFound(err) {
		t.Fatalf("err %v, want not found", err)
	}
	if o.list() != "get-session=not_found" {
		t.Errorf("observed %s", o.list())
	}
}

// TestRequestResume: the request is a merge patch conditional on the
// version read, setting the request and clearing the controller's
// handshake annotations.
func TestRequestResume(t *testing.T) {
	c, got, o := sessionServer(t, http.StatusOK, `{}`)
	s := kelos.Session{Metadata: kelos.Metadata{Name: "ask-gordon", ResourceVersion: "42"}}
	if err := c.RequestResume(context.Background(), s, "r2"); err != nil {
		t.Fatal(err)
	}
	want := sessionRequest{method: http.MethodPatch, path: sessionPath, contentType: "application/merge-patch+json",
		auth: "Bearer " + sessionToken, body: map[string]any{"metadata": map[string]any{"resourceVersion": "42", "annotations": map[string]any{
			"kelos.dev/session-idle-resume-request":              "r2",
			"kelos.dev/session-idle-resume-request-time":         nil,
			"kelos.dev/session-idle-resume-acknowledgement":      nil,
			"kelos.dev/session-idle-resume-acknowledgement-time": nil,
		}}}}
	if len(*got) != 1 || !reflect.DeepEqual((*got)[0], want) {
		t.Errorf("requests %+v, want %+v", *got, want)
	}
	if o.list() != "patch-session=ok" {
		t.Errorf("observed %s", o.list())
	}
}

func TestAcknowledgeResume(t *testing.T) {
	c, got, _ := sessionServer(t, http.StatusOK, `{}`)
	s := kelos.Session{Metadata: kelos.Metadata{Name: "ask-gordon", ResourceVersion: "43",
		Annotations: map[string]string{kelos.ResumeRequestAnnotation: "r2"}}}
	if err := c.AcknowledgeResume(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"metadata": map[string]any{"resourceVersion": "43", "annotations": map[string]any{
		"kelos.dev/session-idle-resume-acknowledgement":      "r2",
		"kelos.dev/session-idle-resume-acknowledgement-time": nil,
	}}}
	if len(*got) != 1 || !reflect.DeepEqual((*got)[0].body, want) {
		t.Errorf("requests %+v, want body %+v", *got, want)
	}
}

// TestPatchSessionConflict: a Session changed since it was read refuses
// the patch with the API server's status.
func TestPatchSessionConflict(t *testing.T) {
	c, _, _ := sessionServer(t, http.StatusConflict, `{"reason":"Conflict","message":"the object has been modified"}`)
	err := c.RequestResume(context.Background(), kelos.Session{Metadata: kelos.Metadata{Name: "ask-gordon"}}, "r")
	if e, ok := err.(*kelos.Error); !ok || e.Status != http.StatusConflict || e.Reason != "Conflict" ||
		!kelos.IsConflict(err) || kelos.IsAlreadyExists(err) {
		t.Fatalf("err %v, want a 409 Conflict", err)
	}
}

func TestIsConflict(t *testing.T) {
	cases := map[string]struct {
		err  error
		want bool
	}{
		"conflict":       {&kelos.Error{Status: http.StatusConflict, Reason: "Conflict"}, true},
		"already exists": {&kelos.Error{Status: http.StatusConflict, Reason: kelos.ReasonAlreadyExists}, true},
		"not found":      {&kelos.Error{Status: http.StatusNotFound}, false},
		"other error":    {io.EOF, false},
		"none":           {nil, false},
	}
	for name, c := range cases {
		if got := kelos.IsConflict(c.err); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestSessionStates(t *testing.T) {
	yes, no := true, false
	idle := []kelos.Condition{{Type: "Active", Status: "False"}, {Type: "Ready", Status: "False", Reason: "IdlePolicyTriggered"}}
	cases := map[string]struct {
		phase      string
		suspend    *bool
		conditions []kelos.Condition
		bySpec     bool
		idle       bool
	}{
		"ready":                        {kelos.SessionReady, nil, []kelos.Condition{{Type: "Ready", Status: "True"}}, false, false},
		"idle-suspended":               {kelos.SessionSuspended, nil, idle, false, true},
		"idle-suspended, spec false":   {kelos.SessionSuspended, &no, idle, false, true},
		"suspended by its spec":        {kelos.SessionSuspended, &yes, idle, true, false},
		"suspended for another reason": {kelos.SessionSuspended, nil, []kelos.Condition{{Type: "Ready", Status: "False", Reason: "Suspended"}}, false, false},
		"suspended, no condition":      {kelos.SessionSuspended, nil, nil, false, false},
		"pending with the idle reason": {kelos.SessionPending, nil, idle, false, false},
	}
	for name, c := range cases {
		var s kelos.Session
		s.Spec.Suspend, s.Status.Phase, s.Status.Conditions = c.suspend, c.phase, c.conditions
		if s.SuspendedBySpec() != c.bySpec || s.IdleSuspended() != c.idle {
			t.Errorf("%s: by spec %v, idle %v; want %v, %v", name, s.SuspendedBySpec(), s.IdleSuspended(), c.bySpec, c.idle)
		}
	}
}

func TestResumeAcknowledged(t *testing.T) {
	cases := map[string]struct {
		annotations map[string]string
		want        bool
	}{
		"none":             {nil, false},
		"requested":        {map[string]string{kelos.ResumeRequestAnnotation: "r"}, false},
		"acknowledged":     {map[string]string{kelos.ResumeRequestAnnotation: "r", kelos.ResumeAckAnnotation: "r"}, true},
		"an older request": {map[string]string{kelos.ResumeRequestAnnotation: "r2", kelos.ResumeAckAnnotation: "r1"}, false},
		"ack alone":        {map[string]string{kelos.ResumeAckAnnotation: ""}, false},
	}
	for name, c := range cases {
		s := kelos.Session{Metadata: kelos.Metadata{Annotations: c.annotations}}
		if got := s.ResumeAcknowledged(); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
