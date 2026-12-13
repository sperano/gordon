package buildrequest_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/buildrequest"
)

func TestParseManualValid(t *testing.T) {
	body := `{"id":"req-1","image":"lab","environment":"lab","ref":"v1.2","requestedBy":"eric","extra":1}`
	got, problems := buildrequest.ParseManual([]byte(body), loadCatalog(t))
	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
	want := buildrequest.Request{ID: "req-1", Image: "lab", Environment: "lab", Kind: "manual", Ref: "v1.2",
		RequestedBy: "eric", Source: "api"}
	if got != want {
		t.Fatalf("ParseManual = %+v, want %+v", got, want)
	}
}

// TestParseManualLengthLimits: the limits count characters, not bytes,
// and admit exactly their length.
func TestParseManualLengthLimits(t *testing.T) {
	cases := []struct {
		name, ref, actor string
		want             []string
	}{
		{"at the limits", strings.Repeat("r", buildrequest.MaxRefLength),
			strings.Repeat("a", buildrequest.MaxActorLength), nil},
		{"multi-byte at the limits", strings.Repeat("é", buildrequest.MaxRefLength),
			strings.Repeat("é", buildrequest.MaxActorLength), nil},
		{"multi-byte past the limits", strings.Repeat("é", buildrequest.MaxRefLength+1),
			strings.Repeat("é", buildrequest.MaxActorLength+1),
			[]string{"ref: over 200 characters", "requestedBy: over 100 characters"}},
	}
	c := loadCatalog(t)
	for _, tc := range cases {
		body := `{"id":"a","image":"lab","environment":"lab","ref":"` + tc.ref + `","requestedBy":"` + tc.actor + `"}`
		if _, got := buildrequest.ParseManual([]byte(body), c); !slices.Equal(got, tc.want) {
			t.Errorf("%s: problems = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestParseManualProblems(t *testing.T) {
	long := strings.Repeat("r", buildrequest.MaxRefLength+1)
	actor := strings.Repeat("a", buildrequest.MaxActorLength+1)
	cases := []struct {
		name, body string
		want       []string
	}{
		{"not JSON", `nope`, []string{buildrequest.BodyProblem}},
		{"trailing data", `{"id":"a"} }`, []string{buildrequest.BodyProblem}},
		{"not strings", `{"id":1}`, []string{buildrequest.BodyProblem}},
		{"every field", `{"id":"Bad","image":"nope","environment":"prod","ref":"","requestedBy":"a\nb"}`, []string{
			"id: " + buildrequest.IDRule, `image: "nope" is not in the catalogue`, "ref: required",
			"requestedBy: must be a single line, without control characters"}},
		{"wrong environment", `{"id":"a","image":"lab","environment":"prod","ref":"` + long + `","requestedBy":"` +
			actor + `"}`, []string{`environment: image "lab" is not built for "prod"`, "ref: over 200 characters",
			"requestedBy: over 100 characters"}},
	}
	c := loadCatalog(t)
	for _, tc := range cases {
		_, got := buildrequest.ParseManual([]byte(tc.body), c)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: problems = %q, want %q", tc.name, got, tc.want)
		}
	}
}
