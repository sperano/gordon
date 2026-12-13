package buildrequest_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/buildrequest"
)

func TestRepositoryAndBranchImages(t *testing.T) {
	c := loadCatalog(t)
	repo := buildrequest.RepositoryImages(c.Images(), "sperano/app")
	if got := names(repo); !slices.Equal(got, []string{"api", "plain", "web"}) {
		t.Fatalf("RepositoryImages = %v, want [api plain web] (lab has no onPush)", got)
	}
	if got := names(buildrequest.BranchImages(repo, "release")); !slices.Equal(got, []string{"web"}) {
		t.Fatalf("BranchImages(release) = %v, want [web]", got)
	}
	if got := names(buildrequest.BranchImages(repo, "dev")); len(got) != 0 {
		t.Fatalf("BranchImages(dev) = %v, want none", got)
	}
}

func TestAdmitted(t *testing.T) {
	c := loadCatalog(t)
	repo := buildrequest.RepositoryImages(c.Images(), "sperano/app")
	cases := []struct {
		files []string
		want  []string
	}{
		{[]string{"web/index.html"}, []string{"api", "plain", "web"}},
		{[]string{"docs/readme.md"}, []string{"plain"}},
		{[]string{"docs/readme.md", "go.mod"}, []string{"api", "plain"}},
		{nil, []string{"plain"}},
	}
	for _, tc := range cases {
		if got := names(buildrequest.Admitted(repo, tc.files)); !slices.Equal(got, tc.want) {
			t.Errorf("Admitted(%v) = %v, want %v", tc.files, got, tc.want)
		}
	}
	if !buildrequest.HasFilePatterns(repo[0]) || buildrequest.HasFilePatterns(repo[1]) {
		t.Fatalf("HasFilePatterns: api has patterns, plain has none")
	}
}

func TestMatchesFilePaths(t *testing.T) {
	cases := []struct {
		name                    string
		files, include, exclude []string
		want                    bool
	}{
		{"no patterns", nil, nil, nil, true},
		{"include matches", []string{"a/b.go"}, []string{"a/**"}, nil, true},
		{"include misses", []string{"c/b.go"}, []string{"a/**"}, nil, false},
		{"all excluded", []string{"docs/x"}, nil, []string{"docs/**"}, false},
		{"one left", []string{"docs/x", "y"}, nil, []string{"docs/**"}, true},
		{"included file excluded", []string{"a/x.md"}, []string{"a/**"}, []string{"**/*.md"}, false},
		{"malformed glob matches nothing", []string{"a"}, []string{"["}, nil, false},
	}
	for _, tc := range cases {
		if got := buildrequest.MatchesFilePaths(tc.files, tc.include, tc.exclude); got != tc.want {
			t.Errorf("%s: MatchesFilePaths = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPushRequest(t *testing.T) {
	c := loadCatalog(t)
	img, _ := c.Lookup("web", "prod")
	got := buildrequest.PushRequest(img, "main", shaA, "  eric ")
	want := buildrequest.Request{ID: buildrequest.HeadID("push", "web", "prod", shaA), Image: "web",
		Environment: "prod", Kind: "branch-head", Branch: "main", SHA: shaA, RequestedBy: "github:eric", Source: "push"}
	if got != want {
		t.Fatalf("PushRequest = %+v, want %+v", got, want)
	}
	if got := buildrequest.PushRequest(img, "main", shaA, " ").RequestedBy; got != "github:unknown" {
		t.Fatalf("PushRequest without a pusher: requestedBy %q, want github:unknown", got)
	}
}

func TestReconcileRequest(t *testing.T) {
	c := loadCatalog(t)
	img, _ := c.Lookup("web", "prod")
	got := buildrequest.ReconcileRequest(img, "release", shaB)
	want := buildrequest.Request{ID: buildrequest.HeadID("reconcile", "web", "prod", shaB), Image: "web",
		Environment: "prod", Kind: "branch-head", Branch: "release", SHA: shaB, RequestedBy: "gordon:reconcile",
		Source: "reconcile"}
	if got != want {
		t.Fatalf("ReconcileRequest = %+v, want %+v", got, want)
	}
}
