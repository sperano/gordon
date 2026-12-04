package upstream

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const (
	branchBase = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"
	branchHead = "9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a291807"
)

// branchServer answers the branch with head and the compare with files;
// paths records the paths read.
func branchServer(t *testing.T, head string, files []string, paths *[]string) GitHub {
	return GitHub{Client: func() *Client {
		c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, r *http.Request) {
			*paths = append(*paths, r.URL.Path+"?"+r.URL.RawQuery)
			switch {
			case r.URL.Path == "/repos/sperano/hollingsworth/branches/main":
				fmt.Fprintf(w, `{"commit":{"sha":%q}}`, head)
			case strings.HasPrefix(r.URL.Path, "/repos/sperano/hollingsworth/compare/"):
				fmt.Fprint(w, `{"files":[`+strings.Join(files, ",")+`]}`)
			default:
				http.NotFound(w, r)
			}
		})
		return c
	}()}
}

func TestBranchSince(t *testing.T) {
	var paths []string
	g := branchServer(t, branchHead, []string{`{"filename":"a.md"}`, `{"filename":"b/c.md","previous_filename":"b/old.md"}`}, &paths)
	head, files, truncated, err := g.BranchSince(ctx, "sperano/hollingsworth", "main", branchBase)
	if err != nil {
		t.Fatal(err)
	}
	if head != branchHead || truncated || !reflect.DeepEqual(files, []string{"a.md", "b/c.md", "b/old.md"}) {
		t.Fatalf("BranchSince = %s %v %v", head, files, truncated)
	}
	want := []string{"/repos/sperano/hollingsworth/branches/main?",
		"/repos/sperano/hollingsworth/compare/" + branchBase + "..." + branchHead + "?per_page=1"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("paths %v, want %v", paths, want)
	}
}

func TestBranchSinceAtBaseComparesNothing(t *testing.T) {
	var paths []string
	head, files, truncated, err := branchServer(t, branchBase, nil, &paths).BranchSince(ctx, "sperano/hollingsworth", "main", branchBase)
	if err != nil || head != branchBase || files != nil || truncated || len(paths) != 1 {
		t.Fatalf("BranchSince = %s %v %v %v after %v", head, files, truncated, err, paths)
	}
}

func TestBranchSinceTruncated(t *testing.T) {
	var many []string
	for i := range compareFilesCap {
		many = append(many, fmt.Sprintf(`{"filename":"f%d"}`, i))
	}
	var paths []string
	_, files, truncated, err := branchServer(t, branchHead, many, &paths).BranchSince(ctx, "sperano/hollingsworth", "main", branchBase)
	if err != nil || !truncated || len(files) != compareFilesCap {
		t.Fatalf("BranchSince = %d files, truncated %v, %v", len(files), truncated, err)
	}
	_, _, truncated, err = branchServer(t, branchHead, many[1:], &paths).BranchSince(ctx, "sperano/hollingsworth", "main", branchBase)
	if err != nil || truncated {
		t.Fatalf("one under the cap: truncated %v, %v", truncated, err)
	}
}

func TestBranchSinceRefusals(t *testing.T) {
	var paths []string
	g := branchServer(t, "not-a-sha", nil, &paths)
	if _, _, _, err := g.BranchSince(ctx, "sperano/hollingsworth", "main", branchBase); err == nil ||
		!strings.Contains(err.Error(), "branch main of sperano/hollingsworth has no head commit") {
		t.Errorf("headless branch: %v", err)
	}
	for name, args := range map[string][3]string{
		"repository": {"sperano/..", "main", branchBase},
		"branch":     {"sperano/hollingsworth", "", branchBase},
		"dot branch": {"sperano/hollingsworth", "a/../b", branchBase},
		"base":       {"sperano/hollingsworth", "main", "abc"},
	} {
		var e *Error
		_, _, _, err := g.BranchSince(ctx, args[0], args[1], args[2])
		if !errors.As(err, &e) || e.Class != Invalid {
			t.Errorf("%s: %v, want invalid", name, err)
		}
	}
	if len(paths) != 1 {
		t.Errorf("paths %v, want only the headless branch's read", paths)
	}
}
