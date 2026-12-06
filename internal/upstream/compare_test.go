package upstream

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

const (
	compareBase = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"
	compareHead = "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a291807"
)

func TestGitHubContains(t *testing.T) {
	cases := map[string]bool{"identical": true, "ahead": true, "behind": false, "diverged": false}
	for status, want := range cases {
		var paths []string
		c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, r *http.Request) {
			paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
			fmt.Fprintf(w, `{"status":%q}`, status)
		})
		got, err := GitHub{c}.Contains(ctx, "o/r", compareBase, compareHead)
		if err != nil || got != want {
			t.Errorf("%s: Contains = %v, %v; want %v", status, got, err, want)
		}
		if wantPath := "/repos/o/r/compare/" + compareBase + "..." + compareHead + "?per_page=1"; len(paths) != 1 || paths[0] != wantPath {
			t.Errorf("%s: paths %v, want [%s]", status, paths, wantPath)
		}
	}
}

func TestGitHubContainsSameCommitAsksNothing(t *testing.T) {
	calls := 0
	c, _ := client(t, ProviderGitHub, func(http.ResponseWriter, *http.Request) { calls++ })
	got, err := GitHub{c}.Contains(ctx, "o/r", compareBase, compareBase)
	if err != nil || !got || calls != 0 {
		t.Fatalf("Contains = %v, %v after %d requests; want true with none", got, err, calls)
	}
}

func TestGitHubContainsRefusesBadInputsWithoutARequest(t *testing.T) {
	calls := 0
	g := GitHub{func() *Client {
		c, _ := client(t, ProviderGitHub, func(http.ResponseWriter, *http.Request) { calls++ })
		return c
	}()}
	for name, args := range map[string][3]string{
		"repository": {"o/..", compareBase, compareHead},
		"base":       {"o/r", "abc", compareHead},
		"head":       {"o/r", compareBase, "main"},
	} {
		var e *Error
		got, err := g.Contains(ctx, args[0], args[1], args[2])
		if got || !errors.As(err, &e) || e.Class != Invalid {
			t.Errorf("%s: Contains = %v, %v; want an invalid error", name, got, err)
		}
	}
	if calls != 0 {
		t.Errorf("%d requests, want none", calls)
	}
}

func TestGitHubContainsReturnsTheReadError(t *testing.T) {
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	if got, err := (GitHub{c}).Contains(ctx, "o/r", compareBase, compareHead); got || err == nil {
		t.Fatalf("Contains = %v, %v; want the read error", got, err)
	}
}

func TestGitHubPullRequestMergeSHA(t *testing.T) {
	cases := map[string]struct{ body, want string }{
		"merged": {`{"number":7,"state":"closed","merged":true,"merge_commit_sha":"` + compareHead + `"}`, compareHead},
		// GitHub sends the test merge commit of an open pull request.
		"open": {`{"number":7,"state":"open","merged":false,"merge_commit_sha":"` + compareHead + `"}`, ""},
	}
	for name, c := range cases {
		cl, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, c.body) })
		pr, err := GitHub{cl}.PullRequest(ctx, "sperano/gordon", 7, false)
		if err != nil || pr.MergeSHA != c.want {
			t.Errorf("%s: MergeSHA = %q, %v; want %q", name, pr.MergeSHA, err, c.want)
		}
	}
}
