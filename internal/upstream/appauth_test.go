package upstream

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/githubapp"
)

const (
	appKeyBits     = 2048
	installationID = "77"
	tokenLifetime  = time.Hour
	// renewWithin is githubapp's renewBefore: a token this close to its
	// expiry is replaced.
	renewWithin = 5 * time.Minute
)

var (
	appKeyOnce sync.Once
	appKey     *rsa.PrivateKey
)

func testAppKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	appKeyOnce.Do(func() {
		k, err := rsa.GenerateKey(rand.Reader, appKeyBits)
		if err != nil {
			t.Fatal(err)
		}
		appKey = k
	})
	return appKey
}

var appEpoch = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// fakeGitHub mints installation tokens and answers pull request reads.
type fakeGitHub struct {
	mu sync.Mutex
	// mints are the access_tokens bodies received, in order.
	mints []string
	// reads are the Authorization headers of the reads received.
	reads []string
	// mintStatus and mintHeader are the mint's answer when not 201.
	mintStatus int
	mintHeader map[string]string
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodPost && r.URL.Path == "/app/installations/"+installationID+"/access_tokens" {
		var body json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mints = append(f.mints, string(body))
		if f.mintStatus != 0 {
			for k, v := range f.mintHeader {
				w.Header().Set(k, v)
			}
			w.WriteHeader(f.mintStatus)
			fmt.Fprint(w, `{"message":"no"}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"token":"ghs_%d","expires_at":%q}`, len(f.mints),
			appEpoch.Add(tokenLifetime).Format(time.RFC3339))
		return
	}
	f.reads = append(f.reads, r.Header.Get("Authorization"))
	fmt.Fprint(w, `{"number":7}`)
}

func appReader(t *testing.T, f *fakeGitHub, now *time.Time) GitHub {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	app := &githubapp.App{AppID: "1234", InstallationID: installationID, Key: testAppKey(t), BaseURL: srv.URL,
		HTTP: srv.Client(), Now: func() time.Time { return *now }}
	return GitHub{Client: &Client{Provider: ProviderGitHub, BaseURL: srv.URL, HTTP: srv.Client(),
		Auth: GitHubAppAuth{App: app}}}
}

const readMint = `{"permissions":{"checks":"read","contents":"read","metadata":"read","pull_requests":"read"},` +
	`"repositories":["gordon"]}`

func TestGitHubAppAuthReadsWithANarrowedCachedToken(t *testing.T) {
	f := &fakeGitHub{}
	now := appEpoch
	g := appReader(t, f, &now)
	for range 2 {
		if _, err := g.PullRequest(ctx, "sperano/gordon", 7, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.mints) != 1 || f.mints[0] != readMint {
		t.Fatalf("mints %q, want one %s", f.mints, readMint)
	}
	if want := []string{"Bearer ghs_1", "Bearer ghs_1"}; fmt.Sprint(f.reads) != fmt.Sprint(want) {
		t.Fatalf("reads authorized %q, want %q", f.reads, want)
	}
}

func TestGitHubAppAuthRenewsBeforeExpiry(t *testing.T) {
	f := &fakeGitHub{}
	now := appEpoch
	g := appReader(t, f, &now)
	if _, err := g.PullRequest(ctx, "sperano/gordon", 7, false); err != nil {
		t.Fatal(err)
	}
	now = appEpoch.Add(tokenLifetime - renewWithin)
	if _, err := g.PullRequest(ctx, "sperano/gordon", 7, false); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Bearer ghs_1", "Bearer ghs_2"}; fmt.Sprint(f.reads) != fmt.Sprint(want) {
		t.Fatalf("reads authorized %q, want %q (a renewal %s before expiry)", f.reads, want, renewWithin)
	}
}

func TestGitHubAppAuthMintFailures(t *testing.T) {
	cases := map[string]struct {
		status int
		header map[string]string
		want   Class
		limit  error
	}{
		"refused":             {http.StatusUnprocessableEntity, nil, Unauthorized, githubapp.ErrRefused},
		"forbidden":           {http.StatusForbidden, map[string]string{"X-RateLimit-Remaining": "4999"}, Unauthorized, githubapp.ErrRefused},
		"too many requests":   {http.StatusTooManyRequests, nil, RateLimited, githubapp.ErrRateLimited},
		"primary limit spent": {http.StatusForbidden, map[string]string{"X-RateLimit-Remaining": "0"}, RateLimited, githubapp.ErrRateLimited},
		"secondary limit":     {http.StatusForbidden, map[string]string{"Retry-After": "60"}, RateLimited, githubapp.ErrRateLimited},
		"unavailable":         {http.StatusBadGateway, nil, Unavailable, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fakeGitHub{mintStatus: tc.status, mintHeader: tc.header}
			now := appEpoch
			_, err := appReader(t, f, &now).PullRequest(ctx, "sperano/gordon", 7, false)
			var e *Error
			if !errors.As(err, &e) || e.Class != tc.want || e.Path != "/repos/sperano/gordon/pulls/7" || e.Status != 0 {
				t.Fatalf("err = %#v, want class %s on the read's path", err, tc.want)
			}
			if tc.limit != nil && !errors.Is(err, tc.limit) {
				t.Fatalf("err = %v, want it to wrap %v", err, tc.limit)
			}
			if len(f.reads) != 0 {
				t.Fatalf("read sent without a token: %q", f.reads)
			}
		})
	}
}

func TestGitHubAppAuthRefusesAPathWithoutARepository(t *testing.T) {
	cases := map[string]string{
		"not under repos": "/user",
		"owner only":      "/repos/sperano",
		"dot segment":     "/repos/sperano/../pulls",
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := GitHubAppAuth{}.Authorization(ctx, path)
			var e *Error
			if !errors.As(err, &e) || e.Class != Invalid {
				t.Fatalf("Authorization(%q) = %v, want Invalid", path, err)
			}
		})
	}
	if name, ok := repoName("/repos/sperano/gordon"); !ok || name != "gordon" {
		t.Fatalf("repoName of a bare repository path = %q, %v", name, ok)
	}
}
