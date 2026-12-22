package upstream

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/githubapp"
)

// fakeAppTokens mints "ghs_installation" or fails with err, recording
// the repository and permissions asked for.
type fakeAppTokens struct {
	err   error
	repo  string
	perms map[string]string
}

func (f *fakeAppTokens) Token(_ context.Context, repo string, perms map[string]string) (string, error) {
	f.repo, f.perms = repo, perms
	return "ghs_installation", f.err
}

// TestRateLimitsReadsAsTheInstallation: AsInstallation reads /rate_limit
// with the installation's metadata token for no repository, GitHub's
// headers and the reader's observer, and leaves the reader's own
// authorizer as it was.
func TestRateLimitsReadsAsTheInstallation(t *testing.T) {
	var auth, version string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != rateLimitPath {
			http.NotFound(w, r)
			return
		}
		auth, version = r.Header.Get("Authorization"), r.Header.Get("X-GitHub-Api-Version")
		_, _ = w.Write([]byte(`{"resources":{"core":{"limit":5000,"used":1,"remaining":4999,"reset":1797001200},
			"graphql":{"limit":5000,"used":0,"reset":1797001200}}}`))
	}))
	t.Cleanup(srv.Close)
	var results []string
	repoAuth := GitHubAppAuth{App: &fakeAppTokens{}}
	reader := GitHub{Client: &Client{Provider: ProviderGitHub, BaseURL: srv.URL, Headers: GitHubHeaders,
		HTTP: srv.Client(), Auth: repoAuth,
		Observe: func(_, result string, _ time.Duration) { results = append(results, result) }}}
	tokens := &fakeAppTokens{}
	got, err := reader.AsInstallation(tokens).RateLimits(ctx)
	if err != nil {
		t.Fatal(err)
	}
	five, one, rest := 5000, 1, 4999
	zero := 0
	want := map[string]RateLimit{
		"core":    {Limit: &five, Used: &one, Remaining: &rest, Reset: 1797001200},
		"graphql": {Limit: &five, Used: &zero, Reset: 1797001200},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rate limits %+v, want %+v", got, want)
	}
	if auth != "Bearer ghs_installation" || version != GitHubAPIVersion || tokens.repo != "" ||
		!reflect.DeepEqual(tokens.perms, githubapp.Metadata) {
		t.Errorf("sent %q, version %q; minted for %q with %v", auth, version, tokens.repo, tokens.perms)
	}
	if !reflect.DeepEqual(results, []string{ResultOK}) {
		t.Errorf("observed %q, want one ok", results)
	}
	if reader.Client.Auth != repoAuth {
		t.Errorf("reader's authorizer became %+v", reader.Client.Auth)
	}
}

// TestGitHubInstallationAuthMintFailures: a refused mint is
// Unauthorized, a rate-limited one RateLimited (each wrapping its
// cause), and any other failure is returned as is.
func TestGitHubInstallationAuthMintFailures(t *testing.T) {
	other := errors.New("dial failed")
	for name, tc := range map[string]struct {
		err  error
		want Class
	}{
		"refused":      {githubapp.ErrRefused, Unauthorized},
		"rate limited": {githubapp.ErrRateLimited, RateLimited},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := GitHubInstallationAuth{App: &fakeAppTokens{err: tc.err}}.Authorization(ctx, rateLimitPath)
			var e *Error
			if !errors.As(err, &e) || e.Class != tc.want || e.Provider != ProviderGitHub || !errors.Is(err, tc.err) {
				t.Fatalf("err = %#v, want class %s wrapping %v", err, tc.want, tc.err)
			}
		})
	}
	if _, err := (GitHubInstallationAuth{App: &fakeAppTokens{err: other}}).Authorization(ctx, rateLimitPath); err != other {
		t.Fatalf("err = %v, want %v as is", err, other)
	}
}
