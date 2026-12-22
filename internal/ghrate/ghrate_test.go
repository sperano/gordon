package ghrate

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/upstream"
)

var readAt = time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC)

// resetEpoch is 2026-12-11 15:00:00 UTC.
const resetEpoch = 1797001200

const answer = `{"resources":{
	"core":{"limit":9300,"used":1300,"remaining":8000,"reset":1797001200},
	"graphql":{"limit":5000,"used":0,"remaining":5000,"reset":1797001200},
	"search":{"limit":30,"used":0,"remaining":30,"reset":1797001200}},
	"rate":{"limit":9300,"used":1300,"remaining":8000,"reset":1797001200}}`

type fakeTokens struct {
	err         error
	repo, perms string
}

func (f *fakeTokens) Token(_ context.Context, repo string, perms map[string]string) (string, error) {
	f.repo = repo
	for k, v := range perms {
		f.perms += k + "=" + v
	}
	return "ghs_installation", f.err
}

type fakeRecorder struct {
	got []store.GitHubRateLimit
	err error
}

func (f *fakeRecorder) RecordGitHubRateLimits(_ context.Context, l []store.GitHubRateLimit) error {
	f.got = l
	return f.err
}

// sent is what the fake GitHub was sent: the request's Authorization,
// Accept and API version headers.
type sent struct{ auth, accept, version string }

// server answers GET /rate_limit with status and body, recording the
// headers it was sent.
func server(t *testing.T, status int, body string, got *sent) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/rate_limit" {
			http.NotFound(w, r)
			return
		}
		*got = sent{r.Header.Get("Authorization"), r.Header.Get("Accept"), r.Header.Get("X-GitHub-Api-Version")}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

// observed is one request the upstream observer recorded.
type observed struct{ provider, result string }

// poller reads s through the shared GitHub reader as the installation of
// tokens, recording what the reader's observer was told in obs.
func poller(s *httptest.Server, tokens upstream.AppTokens, rec Recorder, log *bytes.Buffer, obs *[]observed) *Poller {
	reader := upstream.GitHub{Client: &upstream.Client{Provider: upstream.ProviderGitHub, BaseURL: s.URL,
		Headers: upstream.GitHubHeaders, HTTP: s.Client(),
		Observe: func(provider, result string, _ time.Duration) {
			*obs = append(*obs, observed{provider, result})
		}}}
	return &Poller{GitHub: reader.AsInstallation(tokens), Store: rec, Now: func() time.Time { return readAt },
		Log: slog.New(slog.NewTextHandler(log, nil))}
}

// TestOnceRecordsCoreAndGraphQL: the installation's core and graphql
// limits are read with a metadata-only token for no repository and
// recorded at the poller's clock; other resources are left out.
func TestOnceRecordsCoreAndGraphQL(t *testing.T) {
	var got sent
	var obs []observed
	s := server(t, http.StatusOK, answer, &got)
	tokens, rec := &fakeTokens{}, &fakeRecorder{}
	if err := poller(s, tokens, rec, &bytes.Buffer{}, &obs).Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	reset := time.Unix(resetEpoch, 0).UTC()
	want := []store.GitHubRateLimit{
		{Resource: "core", Limit: 9300, Remaining: 8000, Used: 1300, ResetsAt: reset, ReadAt: readAt},
		{Resource: "graphql", Limit: 5000, Remaining: 5000, Used: 0, ResetsAt: reset, ReadAt: readAt},
	}
	if !reflect.DeepEqual(rec.got, want) {
		t.Errorf("recorded %+v, want %+v", rec.got, want)
	}
	if got.auth != "Bearer ghs_installation" || tokens.repo != "" || tokens.perms != "metadata=read" {
		t.Errorf("authorization %q, token for repo %q perms %q; want the installation's metadata token",
			got.auth, tokens.repo, tokens.perms)
	}
	if got.accept != "application/vnd.github+json" || got.version != upstream.GitHubAPIVersion {
		t.Errorf("sent Accept %q and API version %q, want GitHub's headers", got.accept, got.version)
	}
	if want := []observed{{upstream.ProviderGitHub, upstream.ResultOK}}; !reflect.DeepEqual(obs, want) {
		t.Errorf("observed %+v, want %+v", obs, want)
	}
}

// TestOnceFailuresRecordNothing: a refused token, a GitHub error, an
// undecodable answer, an answer missing a resource or a count or with a
// negative count, and a store failure are returned and logged, and
// nothing is recorded; the shared reader observes a failed request as
// its class.
func TestOnceFailuresRecordNothing(t *testing.T) {
	refused := errors.New("github app token refused for the installation")
	stored := errors.New("store down")
	for _, tc := range []struct {
		name               string
		status             int
		body               string
		tokenErr, storeErr error
		want               string
		recorded           bool
	}{
		{"token refused", http.StatusOK, answer, refused, nil,
			"github rate limit: github: unavailable on GET /rate_limit: " + refused.Error(), false},
		{"github error", http.StatusUnauthorized, `{"message":"Bad credentials"}`, nil, nil,
			"github rate limit: github: unauthorized (HTTP 401) on GET /rate_limit", false},
		{"undecodable", http.StatusOK, `<html>`, nil, nil,
			"github rate limit: github: invalid (HTTP 200) on GET /rate_limit: " +
				"invalid character '<' looking for beginning of value", false},
		{"no graphql", http.StatusOK, `{"resources":{"core":{"limit":1,"used":0,"remaining":1,"reset":1}}}`,
			nil, nil, "github rate limit: no valid graphql resource in the answer", false},
		{"no remaining", http.StatusOK, `{"resources":{"core":{"limit":1,"used":0,"reset":1}}}`,
			nil, nil, "github rate limit: no valid core resource in the answer", false},
		{"negative used", http.StatusOK, `{"resources":{"core":{"limit":1,"used":-1,"remaining":1,"reset":1}}}`,
			nil, nil, "github rate limit: no valid core resource in the answer", false},
		{"negative remaining", http.StatusOK, `{"resources":{"core":{"limit":1,"used":0,"remaining":-1,"reset":1}}}`,
			nil, nil, "github rate limit: no valid core resource in the answer", false},
		{"negative limit", http.StatusOK, `{"resources":{"core":{"limit":-1,"used":0,"remaining":1,"reset":1}}}`,
			nil, nil, "github rate limit: no valid core resource in the answer", false},
		{"no limit", http.StatusOK, `{"resources":{"core":{"used":0,"remaining":1,"reset":1}}}`,
			nil, nil, "github rate limit: no valid core resource in the answer", false},
		{"no used", http.StatusOK, `{"resources":{"core":{"limit":1,"remaining":1,"reset":1}}}`,
			nil, nil, "github rate limit: no valid core resource in the answer", false},
		{"no reset", http.StatusOK, `{"resources":{"core":{"limit":1,"used":0,"remaining":1}}}`,
			nil, nil, "github rate limit: no valid core resource in the answer", false},
		{"store failure", http.StatusOK, answer, nil, stored, stored.Error(), true},
	} {
		var got sent
		var obs []observed
		s := server(t, tc.status, tc.body, &got)
		rec := &fakeRecorder{err: tc.storeErr}
		var log bytes.Buffer
		err := poller(s, &fakeTokens{err: tc.tokenErr}, rec, &log, &obs).Once(context.Background())
		if err == nil || err.Error() != tc.want {
			t.Errorf("%s: error %v, want %q", tc.name, err, tc.want)
		}
		result := map[string]string{"token refused": "unavailable", "github error": "unauthorized",
			"undecodable": "invalid"}[tc.name]
		if result == "" {
			result = upstream.ResultOK
		}
		if want := []observed{{upstream.ProviderGitHub, result}}; !reflect.DeepEqual(obs, want) {
			t.Errorf("%s: observed %+v, want %+v", tc.name, obs, want)
		}
		if (rec.got != nil) != tc.recorded {
			t.Errorf("%s: recorded %+v", tc.name, rec.got)
		}
		if !strings.Contains(log.String(), `msg="github rate limit not read"`) {
			t.Errorf("%s: failure not logged: %s", tc.name, log.String())
		}
	}
}
