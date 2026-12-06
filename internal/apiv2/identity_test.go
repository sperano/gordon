package apiv2

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// callerRecorder answers 204 and records the caller its request carried.
type callerRecorder struct {
	called bool
	caller string
}

func (c *callerRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.called, c.caller = true, Caller(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// identityRequest is a GET of path carrying users as HeaderUsername
// values, in order.
func identityRequest(path string, users ...string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, u := range users {
		req.Header.Add(HeaderUsername, u)
	}
	return req
}

func TestRequireOwner(t *testing.T) {
	cases := map[string]struct {
		owner  string
		users  []string
		status int
		body   string
	}{
		"owner":           {testOwner, []string{testOwner}, http.StatusNoContent, ""},
		"missing header":  {testOwner, nil, http.StatusUnauthorized, `{"error":"no authenticated identity"}` + "\n"},
		"empty header":    {testOwner, []string{""}, http.StatusUnauthorized, `{"error":"no authenticated identity"}` + "\n"},
		"two usernames":   {testOwner, []string{testOwner, testOwner}, http.StatusUnauthorized, `{"error":"no authenticated identity"}` + "\n"},
		"foreign user":    {testOwner, []string{"mallory"}, http.StatusForbidden, `{"error":"forbidden"}` + "\n"},
		"owner with case": {testOwner, []string{"ERIC"}, http.StatusForbidden, `{"error":"forbidden"}` + "\n"},
		"no owner set":    {"", []string{testOwner}, http.StatusServiceUnavailable, `{"error":"v2 API not configured"}` + "\n"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			next := &callerRecorder{}
			rec := httptest.NewRecorder()
			(&API{owner: tc.owner}).requireOwner(next).ServeHTTP(rec, identityRequest(settingsPath, tc.users...))
			if rec.Code != tc.status || rec.Body.String() != tc.body {
				t.Fatalf("answer %d %q, want %d %q", rec.Code, rec.Body.String(), tc.status, tc.body)
			}
			if wantCalled := tc.status == http.StatusNoContent; next.called != wantCalled {
				t.Fatalf("handler called %v, want %v", next.called, wantCalled)
			}
			if next.called && next.caller != testOwner {
				t.Fatalf("caller %q, want %q", next.caller, testOwner)
			}
		})
	}
}

// TestHealthNeedsNoIdentity: health answers without the header, whether
// or not an owner is configured, and records no caller.
func TestHealthNeedsNoIdentity(t *testing.T) {
	for _, owner := range []string{"", testOwner} {
		next := &callerRecorder{}
		rec := httptest.NewRecorder()
		(&API{owner: owner}).requireOwner(next).ServeHTTP(rec, identityRequest(PathHealth))
		if rec.Code != http.StatusNoContent || next.caller != "" {
			t.Errorf("owner %q: health = %d caller %q, want 204 without a caller", owner, rec.Code, next.caller)
		}
		h := New(&fakeSchema{versions: store.LatestVersions()}, testBuild).WithOwner(owner).Handler()
		if rec := do(t, h, http.MethodGet, PathHealth); rec.Code != http.StatusOK {
			t.Errorf("owner %q: GET %s = %d %s, want 200", owner, PathHealth, rec.Code, rec.Body)
		}
	}
}

// TestUnknownPathNeedsIdentity: a path outside the routes is refused
// before it is found missing, so it reveals nothing to a stranger.
func TestUnknownPathNeedsIdentity(t *testing.T) {
	h := New(&fakeSchema{}, testBuild).WithOwner(testOwner).Handler()
	for _, path := range []string{Prefix, PathHealth + "/x"} {
		if rec := do(t, h, http.MethodGet, path); rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without identity = %d, want 401", path, rec.Code)
		}
	}
}

func TestCallerWithoutOne(t *testing.T) {
	if got := Caller(context.Background()); got != "" {
		t.Fatalf("Caller of a bare context = %q, want none", got)
	}
	if got := Caller(WithCaller(context.Background(), testOwner)); got != testOwner {
		t.Fatalf("Caller = %q, want %q", got, testOwner)
	}
}
