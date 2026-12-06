package argocd

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var ctx = context.Background()

const (
	repo = "sperano/hollingsworth"
	sha  = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"
	rev  = "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a291807"
)

func synced(status string) Application {
	var a Application
	a.Status.Sync.Status = status
	return a
}

func TestRevisionSingleSource(t *testing.T) {
	a := synced(StatusSynced)
	a.Spec.Source = &Source{RepoURL: "https://github.com/sperano/hollingsworth"}
	a.Status.Sync.Revision = rev
	if got, err := a.Revision(repo); got != rev || err != nil {
		t.Fatalf("Revision = %q, %v", got, err)
	}
}

func TestRevisionMultipleSourcesPicksTheRepositorysOwn(t *testing.T) {
	a := synced(StatusSynced)
	a.Spec.Sources = []Source{{RepoURL: "https://github.com/other/chart"}, {RepoURL: "git@github.com:sperano/hollingsworth.git"}}
	a.Status.Sync.Revisions = []string{"chartrev", rev}
	if got, err := a.Revision(repo); got != rev || err != nil {
		t.Fatalf("Revision = %q, %v", got, err)
	}
}

func TestRevisionNotSyncedIsEmpty(t *testing.T) {
	a := synced("OutOfSync")
	a.Spec.Source = &Source{RepoURL: "https://github.com/sperano/hollingsworth"}
	a.Status.Sync.Revision = rev
	if got, err := a.Revision(repo); got != "" || err != nil {
		t.Fatalf("Revision = %q, %v; want empty, nil", got, err)
	}
}

func TestRevisionMissingRevisionIsEmpty(t *testing.T) {
	a := synced(StatusSynced)
	a.Spec.Sources = []Source{{RepoURL: "https://github.com/other/chart"}, {RepoURL: "https://github.com/sperano/hollingsworth"}}
	a.Status.Sync.Revisions = []string{"chartrev"}
	if got, err := a.Revision(repo); got != "" || err != nil {
		t.Fatalf("Revision = %q, %v; want empty, nil", got, err)
	}
}

func TestRevisionNotTracked(t *testing.T) {
	a := synced(StatusSynced)
	a.Spec.Source = &Source{RepoURL: "https://github.com/other/chart"}
	a.Status.Sync.Revision = rev
	if got, err := a.Revision(repo); got != "" || !errors.Is(err, ErrNotTracked) {
		t.Fatalf("Revision = %q, %v; want ErrNotTracked", got, err)
	}
	if _, err := synced(StatusSynced).Revision(repo); !errors.Is(err, ErrNotTracked) {
		t.Fatalf("no source: %v, want ErrNotTracked", err)
	}
}

func TestSameRepository(t *testing.T) {
	cases := map[string]bool{
		"https://github.com/sperano/hollingsworth":             true,
		"https://github.com/sperano/hollingsworth.git":         true,
		"https://github.com/sperano/hollingsworth/":            true,
		"git@github.com:sperano/hollingsworth.git":             true,
		"git@github.com:sperano/hollingsworth":                 true,
		"ssh://git@github.com/sperano/hollingsworth.git":       true,
		"HTTPS://GitHub.com/Sperano/Hollingsworth":             true,
		"https://gitlab.com/sperano/hollingsworth":             false,
		"https://github.com/sperano/hollingsworth-2":           false,
		"https://github.com/other/sperano/hollingsworth":       false,
		"https://example.com/github.com/sperano/hollingsworth": false,
		"": false,
	}
	for url, want := range cases {
		if got := sameRepository(url, repo); got != want {
			t.Errorf("sameRepository(%q) = %v, want %v", url, got, want)
		}
	}
	if !sameRepository("https://github.com/sperano/hollingsworth", "Sperano/HOLLINGSWORTH") {
		t.Error("the repository name is case-sensitive, want insensitive")
	}
}

const appJSON = `{"spec":{"source":{"repoURL":"https://github.com/sperano/hollingsworth"}},` +
	`"status":{"sync":{"status":"Synced","revision":"` + rev + `"}}}`

func clientFor(t *testing.T, tokenFile string, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, Namespace: "argocd", TokenFile: tokenFile, HTTP: srv.Client()}
}

func TestClientApplication(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("tok-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var auths []string
	c := clientFor(t, token, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/apis/argoproj.io/v1alpha1/namespaces/argocd/applications/hollingsworth" ||
			r.Header.Get("Accept") != "application/json" {
			t.Errorf("request %s %s accept %q", r.Method, r.URL.Path, r.Header.Get("Accept"))
		}
		auths = append(auths, r.Header.Get("Authorization"))
		fmt.Fprint(w, appJSON)
	})
	app, err := c.Application(ctx, "hollingsworth")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := app.Revision(repo); got != rev || err != nil {
		t.Fatalf("Revision = %q, %v", got, err)
	}
	if err := os.WriteFile(token, []byte("tok-2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Application(ctx, "hollingsworth"); err != nil {
		t.Fatal(err)
	}
	if len(auths) != 2 || auths[0] != "Bearer tok-1" || auths[1] != "Bearer tok-2" {
		t.Fatalf("Authorization headers %q, want the token re-read per request", auths)
	}
}

func TestClientApplicationWithoutTokenFileSendsNoAuthorization(t *testing.T) {
	c := clientFor(t, "", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Header["Authorization"]; ok {
			t.Errorf("Authorization %q sent", r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, appJSON)
	})
	if _, err := c.Application(ctx, "a"); err != nil {
		t.Fatal(err)
	}
}

func TestClientApplicationErrors(t *testing.T) {
	cases := map[string]struct {
		handler http.HandlerFunc
		token   string
		want    string
	}{
		"not found": {func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) }, "",
			"argocd application a: HTTP 404"},
		"too large": {func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, strings.Repeat(" ", maxBytes+1)) }, "",
			fmt.Sprintf("argocd application a: response over %d bytes", maxBytes)},
		"bad json": {func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "{") }, "",
			"argocd application a: unexpected end of JSON input"},
		"missing token": {func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, appJSON) }, "/nonexistent/token",
			"argocd token: open /nonexistent/token"},
	}
	for name, c := range cases {
		cl := clientFor(t, c.token, c.handler)
		if _, err := cl.Application(ctx, "a"); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: err %v, want prefix %q", name, err, c.want)
		}
	}
}

func TestClientApplicationAtTheLimitDecodes(t *testing.T) {
	pad := strings.Repeat(" ", maxBytes-len(appJSON))
	c := clientFor(t, "", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, appJSON+pad) })
	if _, err := c.Application(ctx, "a"); err != nil {
		t.Fatalf("a body of exactly %d bytes: %v", maxBytes, err)
	}
}

type fakeCommits struct {
	calls  [][3]string
	answer bool
}

func (f *fakeCommits) Contains(_ context.Context, repo, base, head string) (bool, error) {
	f.calls = append(f.calls, [3]string{repo, base, head})
	return f.answer, nil
}

func syncs(t *testing.T, body string, commits *fakeCommits) Syncs {
	return Syncs{Apps: clientFor(t, "", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }), Commits: commits}
}

func TestSyncedNotSyncedAsksNoCommits(t *testing.T) {
	commits := &fakeCommits{answer: true}
	body := strings.Replace(appJSON, `"Synced"`, `"OutOfSync"`, 1)
	if ok, err := syncs(t, body, commits).Synced(ctx, "a", repo, sha); ok || err != nil || len(commits.calls) != 0 {
		t.Fatalf("Synced = %v, %v after %v; want false without a compare", ok, err, commits.calls)
	}
}

func TestSyncedAsksWhetherTheRevisionContainsTheCommit(t *testing.T) {
	for _, answer := range []bool{true, false} {
		commits := &fakeCommits{answer: answer}
		ok, err := syncs(t, appJSON, commits).Synced(ctx, "a", repo, sha)
		if ok != answer || err != nil || len(commits.calls) != 1 || commits.calls[0] != [3]string{repo, sha, rev} {
			t.Fatalf("answer %v: Synced = %v, %v after %v", answer, ok, err, commits.calls)
		}
	}
}

func TestSyncedNotTracked(t *testing.T) {
	commits := &fakeCommits{answer: true}
	body := strings.Replace(appJSON, "sperano/hollingsworth", "other/chart", 1)
	ok, err := syncs(t, body, commits).Synced(ctx, "a", repo, sha)
	if ok || !errors.Is(err, ErrNotTracked) || len(commits.calls) != 0 {
		t.Fatalf("Synced = %v, %v after %v; want ErrNotTracked", ok, err, commits.calls)
	}
	want := "argocd application a: the application does not track the repository sperano/hollingsworth"
	if err.Error() != want {
		t.Fatalf("err %q, want %q", err, want)
	}
}

func TestSyncedApplicationErrorIsReturned(t *testing.T) {
	s := syncs(t, `{`, &fakeCommits{})
	if ok, err := s.Synced(ctx, "a", repo, sha); ok || err == nil || !strings.HasPrefix(err.Error(), "argocd application a: ") {
		t.Fatalf("Synced = %v, %v; want the read error", ok, err)
	}
}
