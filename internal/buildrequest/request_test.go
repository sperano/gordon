package buildrequest_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildrequest"
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// TestHeadIDPrefixes: every branch-head id of a commit starts with one
// of its prefixes; a short SHA is taken whole.
func TestHeadIDPrefixes(t *testing.T) {
	want := []string{"push-aaaaaaaaaaaa-", "reconcile-aaaaaaaaaaaa-"}
	if got := buildrequest.HeadIDPrefixes(shaA); !slices.Equal(got, want) {
		t.Fatalf("HeadIDPrefixes = %q, want %q", got, want)
	}
	for _, p := range []string{"push", "reconcile"} {
		if id := buildrequest.HeadID(p, "app", "lab", shaA); !strings.HasPrefix(id, want[0]) && !strings.HasPrefix(id, want[1]) {
			t.Errorf("HeadID %q starts with no prefix of %q", id, want)
		}
	}
	if got := buildrequest.HeadIDPrefixes("abc"); !slices.Equal(got, []string{"push-abc-", "reconcile-abc-"}) {
		t.Fatalf("HeadIDPrefixes(short) = %q", got)
	}
}

func TestHeadID(t *testing.T) {
	// The suffix is the first 6 hex digits of SHA-256("app\x00prod"),
	// e61b11..., and of SHA-256("app\x00lab"), 708c91...: fonderie's ids.
	if got := buildrequest.HeadID("push", "app", "prod", shaA); got != "push-aaaaaaaaaaaa-e61b11" {
		t.Fatalf("HeadID = %q, want push-aaaaaaaaaaaa-e61b11", got)
	}
	if got := buildrequest.HeadID("reconcile", "app", "lab", shaB); got != "reconcile-bbbbbbbbbbbb-708c91" {
		t.Fatalf("HeadID = %q, want reconcile-bbbbbbbbbbbb-708c91", got)
	}
	if got := buildrequest.HeadID("reconcile", "a-long-image-name-20", "env", shaA); !buildrequest.ValidID(got) {
		t.Fatalf("HeadID = %q is not a valid request id", got)
	}
}

func TestValidID(t *testing.T) {
	for id, want := range map[string]bool{
		"a": true, "20261128-120000-ab12": true, strings.Repeat("a", buildrequest.MaxIDLength): true,
		"": false, strings.Repeat("a", buildrequest.MaxIDLength+1): false, "Req-1": false, "-a": false, "a-": false,
	} {
		if got := buildrequest.ValidID(id); got != want {
			t.Errorf("ValidID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestActionRoundTrip(t *testing.T) {
	r := buildrequest.Request{ID: "push-aaaaaaaaaaaa-e61b11", Image: "app", Environment: "prod",
		Kind: buildrequest.KindBranchHead, Branch: "main", SHA: shaA, RequestedBy: "github:eric", Source: "push"}
	a := r.Action()
	want := action.Action{
		Key:    "queue-image-build:image-build/app/prod:push-aaaaaaaaaaaa-e61b11",
		Kind:   action.QueueImageBuild,
		Target: "image-build/app/prod",
		Value:  "push-aaaaaaaaaaaa-e61b11",
		Detail: `{"id":"push-aaaaaaaaaaaa-e61b11","image":"app","environment":"prod","kind":"branch-head",` +
			`"branch":"main","sha":"` + shaA + `","requested_by":"github:eric","source":"push"}`,
	}
	if a != want {
		t.Fatalf("Action = %+v, want %+v", a, want)
	}
	got, err := buildrequest.FromAction(a)
	if err != nil || got != r {
		t.Fatalf("FromAction = %+v, %v; want %+v", got, err, r)
	}
}

func TestFromActionRefuses(t *testing.T) {
	good := buildrequest.Request{ID: "req-1", Image: "app", Environment: "prod", Kind: buildrequest.KindManual,
		Ref: "main", RequestedBy: "eric", Source: "api"}.Action()
	cases := map[string]func(*action.Action){
		"other kind":     func(a *action.Action) { a.Kind = action.AddLabel },
		"bad detail":     func(a *action.Action) { a.Detail = "{" },
		"other target":   func(a *action.Action) { a.Target = action.BuildKey("app", "lab") },
		"other id":       func(a *action.Action) { a.Value = "req-2" },
		"detail missing": func(a *action.Action) { a.Detail = "" },
	}
	for name, mutate := range cases {
		a := good
		mutate(&a)
		if _, err := buildrequest.FromAction(a); err == nil {
			t.Errorf("%s: FromAction accepted %+v", name, a)
		}
	}
}
