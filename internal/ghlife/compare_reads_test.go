package ghlife

import (
	"fmt"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/worker"
)

// TestReadsCompare: a comparison's status and files, each with its blob,
// patch and rename source, read at /compare/{base}...{head} with a branch's slashes
// kept; a listing at GitHub's file cap is truncated.
func TestReadsCompare(t *testing.T) {
	files := []any{map[string]any{"filename": "a.go", "status": "modified", "sha": "f1", "patch": "@@ -1 +1 @@\n-a\n+b"},
		map[string]any{"filename": "r.go", "status": "renamed", "sha": "f2", "previous_filename": "old/r.go"}}
	full := make([]any, compareFileCap)
	for i := range full {
		full[i] = map[string]any{"filename": fmt.Sprintf("f%d", i)}
	}
	r, seen := readsGitHub(t, map[string][]any{
		"/repos/sperano/vigie/compare/release/v2..." + mergeHead: {map[string]any{"status": "ahead", "files": files}},
		"/repos/sperano/vigie/compare/main..." + mergeHead:       {map[string]any{"status": "diverged", "files": full}},
	})
	got, err := r.Compare(ctx, "sperano/vigie", "release/v2", mergeHead)
	want := []worker.ChangedFile{{Filename: "a.go", Status: "modified", SHA: "f1", Patch: "@@ -1 +1 @@\n-a\n+b"},
		{Filename: "r.go", Status: "renamed", SHA: "f2", PreviousFilename: "old/r.go"}}
	if err != nil || got.Status != "ahead" || !slices.Equal(got.Files, want) || got.Truncated {
		t.Errorf("Compare = %+v, %v", got, err)
	}
	got, err = r.Compare(ctx, "sperano/vigie", "main", mergeHead)
	if err != nil || got.Status != "diverged" || len(got.Files) != compareFileCap || !got.Truncated {
		t.Errorf("capped Compare = %s %d truncated %v, %v", got.Status, len(got.Files), got.Truncated, err)
	}
	if want := []string{"/repos/sperano/vigie/compare/release/v2..." + mergeHead,
		"/repos/sperano/vigie/compare/main..." + mergeHead}; !slices.Equal(*seen, want) {
		t.Errorf("reads %v, want %v", *seen, want)
	}
}

// TestReadsCompareRefusesBadRefs: an empty ref, one holding "..", and a
// bad repository are refused for good, with no read.
func TestReadsCompareRefusesBadRefs(t *testing.T) {
	r, seen := readsGitHub(t, nil)
	for _, c := range [][3]string{{"sperano/vigie", "", mergeHead}, {"sperano/vigie", "main", "a..b"},
		{"../x", "main", mergeHead}} {
		if _, err := r.Compare(ctx, c[0], c[1], c[2]); !outcome.IsPermanent(err) {
			t.Errorf("%v: %v, want permanent", c, err)
		}
	}
	if len(*seen) != 0 {
		t.Errorf("reads %v, want none", *seen)
	}
}
