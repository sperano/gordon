package upstream

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestGitHubPullRequestCreatedAt(t *testing.T) {
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"number":7,"state":"open","created_at":"2026-11-22T10:00:00Z"}`)
	})
	pr, err := GitHub{c}.PullRequest(ctx, "sperano/gordon", 7, false)
	if err != nil || !pr.CreatedAt.Equal(time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("CreatedAt = %v, %v", pr.CreatedAt, err)
	}
}

// TestGitHubPullRequestBody: a fresh read carries the body the major
// tasks parse.
func TestGitHubPullRequestBody(t *testing.T) {
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"number":7,"state":"open","body":"| Package | Change |\n"}`)
	})
	pr, err := GitHub{c}.PullRequest(ctx, "sperano/gordon", 7, false)
	if err != nil || pr.Body != "| Package | Change |\n" {
		t.Errorf("Body = %q, %v", pr.Body, err)
	}
}

// A refused read names its route, so a missing permission shows in the
// worker's retry log.
func TestRefusedReadNamesItsRoute(t *testing.T) {
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	_, err := GitHub{c}.PullRequest(ctx, "sperano/gordon", 42, false)
	var e *Error
	if !errors.As(err, &e) || e.Class != Unauthorized || e.Status != http.StatusUnauthorized ||
		e.Path != "/repos/sperano/gordon/pulls/42" {
		t.Fatalf("PullRequest = %#v, want unauthorized on /repos/sperano/gordon/pulls/42", err)
	}
	if want := "github: unauthorized (HTTP 401) on GET /repos/sperano/gordon/pulls/42"; err.Error() != want {
		t.Fatalf("message %q, want %q", err.Error(), want)
	}
}

// failingAuth refuses every credential with an error of no Class.
type failingAuth struct{}

func (failingAuth) Authorization(context.Context, string) (string, error) {
	return "", errors.New("no installation token")
}

// A read that fails before any response (here its credential) still
// names the route it was for; one refused before a request is built names
// none.
func TestFailedReadPathBeforeAnyResponse(t *testing.T) {
	c := &Client{Provider: ProviderGitHub, BaseURL: "http://127.0.0.1:1", Auth: failingAuth{}, HTTP: http.DefaultClient}
	_, err := GitHub{c}.PullRequest(ctx, "sperano/gordon", 7, false)
	var e *Error
	if !errors.As(err, &e) || e.Class != Unavailable || e.Status != 0 || e.Path != "/repos/sperano/gordon/pulls/7" ||
		err.Error() != "github: unavailable on GET /repos/sperano/gordon/pulls/7: no installation token" {
		t.Fatalf("refused credential = %v, want unavailable on GET /repos/sperano/gordon/pulls/7", err)
	}
	_, err = GitHub{c}.PullRequest(ctx, "sperano/gordon", 0, false)
	if !errors.As(err, &e) || e.Path != "" || err.Error() != `github: invalid: pull request "sperano/gordon"#0` {
		t.Fatalf("PullRequest(0) = %v, want an invalid read naming no route", err)
	}
}
