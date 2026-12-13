package upstream

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestGitHubBranchHead(t *testing.T) {
	var paths []string
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		fmt.Fprintf(w, `{"commit":{"sha":%q}}`, compareHead)
	})
	got, err := GitHub{c}.BranchHead(ctx, "o/r", "release/1.0")
	if err != nil || got != compareHead {
		t.Fatalf("BranchHead = %q, %v; want %s", got, err, compareHead)
	}
	if want := "/repos/o/r/branches/release%2F1.0"; len(paths) != 1 || paths[0] != want {
		t.Fatalf("paths %v, want [%s]", paths, want)
	}
}

func TestGitHubBranchHeadRefusesAMalformedAnswer(t *testing.T) {
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"commit":{"sha":"main"}}`)
	})
	var e *Error
	if _, err := (GitHub{c}).BranchHead(ctx, "o/r", "main"); !errors.As(err, &e) || e.Class != Invalid {
		t.Fatalf("BranchHead error = %v, want an invalid read", err)
	}
}

// compareServer answers each comparison path with its body.
func compareServer(t *testing.T, bodies map[string]string, paths *[]string) GitHub {
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, r *http.Request) {
		*paths = append(*paths, r.URL.Path+"?"+r.URL.RawQuery)
		body, ok := bodies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	})
	return GitHub{c}
}

func comparePath(base, head string) string { return "/repos/o/r/compare/" + base + "..." + head }

func TestGitHubNetChangesAhead(t *testing.T) {
	var paths []string
	g := compareServer(t, map[string]string{comparePath(compareBase, compareHead): `{"status":"ahead","files":[
		{"filename":"b.go"},{"filename":"a/new.go","previous_filename":"a/old.go"},{"filename":"b.go"}]}`}, &paths)
	got, err := g.NetChanges(ctx, "o/r", compareBase, compareHead)
	if want := []string{"a/new.go", "a/old.go", "b.go"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("NetChanges = %v, %v; want %v", got, err, want)
	}
	if want := comparePath(compareBase, compareHead) + "?per_page=1"; len(paths) != 1 || paths[0] != want {
		t.Fatalf("paths %v, want [%s]", paths, want)
	}
}

// TestGitHubNetChangesIdentical: the same commit changes nothing, read
// with the forward comparison alone.
func TestGitHubNetChangesIdentical(t *testing.T) {
	var paths []string
	g := compareServer(t, map[string]string{comparePath(compareBase, compareHead): `{"status":"identical","files":[]}`}, &paths)
	got, err := g.NetChanges(ctx, "o/r", compareBase, compareHead)
	if err != nil || len(got) != 0 {
		t.Fatalf("NetChanges = %v, %v; want none", got, err)
	}
	if want := comparePath(compareBase, compareHead) + "?per_page=1"; len(paths) != 1 || paths[0] != want {
		t.Fatalf("paths %v, want [%s]", paths, want)
	}
}

func TestGitHubNetChangesReadsTheReverseWhenNotAhead(t *testing.T) {
	for _, status := range []string{"behind", "diverged"} {
		var paths []string
		g := compareServer(t, map[string]string{
			comparePath(compareBase, compareHead): `{"status":"` + status + `","files":[{"filename":"head.go"}]}`,
			comparePath(compareHead, compareBase): `{"status":"ahead","files":[{"filename":"base.go"},{"filename":"head.go"}]}`,
		}, &paths)
		got, err := g.NetChanges(ctx, "o/r", compareBase, compareHead)
		if want := []string{"base.go", "head.go"}; err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: NetChanges = %v, %v; want %v", status, got, err, want)
		}
		if len(paths) != 2 {
			t.Errorf("%s: paths %v, want both comparisons", status, paths)
		}
	}
}

func TestGitHubNetChangesFailures(t *testing.T) {
	full := `{"status":"ahead","files":[` + strings.TrimSuffix(strings.Repeat(`{"filename":"f"},`, compareFilesCap), ",") + `]}`
	cases := map[string]struct {
		bodies map[string]string
		check  func(error) bool
	}{
		"file limit": {map[string]string{comparePath(compareBase, compareHead): full},
			func(err error) bool { return errors.Is(err, ErrIncompleteCompare) }},
		"reverse at the limit": {map[string]string{
			comparePath(compareBase, compareHead): `{"status":"diverged","files":[]}`,
			comparePath(compareHead, compareBase): full},
			func(err error) bool { return errors.Is(err, ErrIncompleteCompare) }},
		"unknown status": {map[string]string{comparePath(compareBase, compareHead): `{"status":"weird"}`},
			func(err error) bool { return err != nil && strings.Contains(err.Error(), `unknown status "weird"`) }},
		"read error": {map[string]string{},
			func(err error) bool { var e *Error; return errors.As(err, &e) && e.Class == NotFound }},
		"reverse read error": {map[string]string{comparePath(compareBase, compareHead): `{"status":"behind"}`},
			func(err error) bool { var e *Error; return errors.As(err, &e) && e.Class == NotFound }},
	}
	for name, tc := range cases {
		var paths []string
		got, err := compareServer(t, tc.bodies, &paths).NetChanges(ctx, "o/r", compareBase, compareHead)
		if got != nil || !tc.check(err) {
			t.Errorf("%s: NetChanges = %v, %v", name, got, err)
		}
	}
}

func TestGitHubBuildReadsRefuseBadInputsWithoutARequest(t *testing.T) {
	calls := 0
	c, _ := client(t, ProviderGitHub, func(http.ResponseWriter, *http.Request) { calls++ })
	g := GitHub{c}
	invalid := func(err error) bool { var e *Error; return errors.As(err, &e) && e.Class == Invalid }
	if _, err := g.BranchHead(ctx, "o/..", "main"); !invalid(err) {
		t.Errorf("BranchHead(o/..) = %v", err)
	}
	if _, err := g.BranchHead(ctx, "o/r", ""); !invalid(err) {
		t.Errorf("BranchHead(no branch) = %v", err)
	}
	if _, err := g.NetChanges(ctx, "o/r", "main", compareHead); !invalid(err) {
		t.Errorf("NetChanges(bad base) = %v", err)
	}
	if _, err := g.LatestCheckRuns(ctx, "o/r", "main"); !invalid(err) {
		t.Errorf("LatestCheckRuns(bad sha) = %v", err)
	}
	if calls != 0 {
		t.Errorf("%d requests, want none", calls)
	}
}

func TestGitHubLatestCheckRuns(t *testing.T) {
	var paths []string
	c, _ := client(t, ProviderGitHub, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		fmt.Fprint(w, `{"check_runs":[
			{"id":5,"name":"test","status":"completed","conclusion":"failure"},
			{"id":3,"name":"lint","status":"in_progress","conclusion":null},
			{"id":9,"name":"test","status":"completed","conclusion":"success"},
			{"id":1,"name":"lint","status":"completed","conclusion":"failure"},
			{"id":7,"name":"","status":"completed","conclusion":"success"}]}`)
	})
	got, err := GitHub{c}.LatestCheckRuns(ctx, "o/r", compareHead)
	want := []CheckRun{{"test", "completed", "success"}, {"lint", "in_progress", ""}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("LatestCheckRuns = %+v, %v; want %+v", got, err, want)
	}
	if want := "/repos/o/r/commits/" + compareHead + "/check-runs?per_page=100"; len(paths) != 1 || paths[0] != want {
		t.Fatalf("paths %v, want [%s]", paths, want)
	}
}
