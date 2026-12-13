package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

const zeroSHA = "0000000000000000000000000000000000000000"

// buildCatalog: on sperano/hollingsworth, "web" builds main and release
// on a change under web/, "plain" builds main on any push; "tool" is
// built on request only.
const buildCatalog = `{
  "web": {"repository": "sperano/hollingsworth", "environment": "prod", "branches": ["main", "release"],
    "platforms": ["linux/amd64"], "onPush": {"branches": ["main", "release"], "filePatterns": {"include": ["web/**"]}}},
  "plain": {"repository": "sperano/hollingsworth", "environment": "prod", "branches": ["main"],
    "platforms": ["linux/amd64"], "onPush": {"branches": ["main"]}},
  "tool": {"repository": "sperano/tool", "environment": "lab", "branches": ["main"], "platforms": ["linux/arm64"]}
}`

func buildRouter(t *testing.T) route.Router {
	t.Helper()
	c, err := buildcatalog.Load([]byte(buildCatalog))
	if err != nil {
		t.Fatal(err)
	}
	r := router()
	r.Builds = c
	return r
}

// buildPush is a push of pushSHA to ref of pushRepo from before, by
// eric; created sets the payload's created flag.
func buildPush(t *testing.T, ref, before string, created bool) event.Delivery {
	t.Helper()
	body := map[string]any{"ref": ref, "before": before, "after": pushSHA, "created": created,
		"repository": map[string]any{"full_name": pushRepo}, "pusher": map[string]any{"name": "eric"},
		// A merge lists files the push did not change: never read.
		"commits": []map[string]any{{"modified": []string{"web/merged-in.html"}}}}
	return signed(t, event.SourceGitHub, map[string]string{"X-GitHub-Event": "push", "X-GitHub-Delivery": "p1"}, body)
}

// built lists the images a decision's image-build-push family queues,
// checking each action is the push's request.
func built(t *testing.T, d route.Decision, branch string) []string {
	t.Helper()
	var out []string
	for _, fd := range d.Families {
		if fd.Family != run.ImageBuildPush {
			continue
		}
		for _, a := range fd.Actions {
			r, err := buildrequest.FromAction(a)
			if err != nil {
				t.Fatal(err)
			}
			want := buildrequest.Request{ID: buildrequest.HeadID("push", r.Image, "prod", pushSHA), Image: r.Image,
				Environment: "prod", Kind: "branch-head", Branch: branch, SHA: pushSHA, RequestedBy: "github:eric",
				Source: "push"}
			if r != want {
				t.Fatalf("request %+v, want %+v", r, want)
			}
			out = append(out, r.Image)
		}
	}
	return out
}

func TestPushBuildsMatchFilePatternsOnTheNetChange(t *testing.T) {
	r := buildRouter(t)
	cases := []struct {
		name    string
		changes *route.PushChanges
		images  []string
		reason  string
	}{
		{"web changed", &route.PushChanges{Files: []string{"web/index.html"}}, []string{"plain", "web"}, ""},
		{"web unchanged", &route.PushChanges{Files: []string{"README.md"}}, []string{"plain"}, ""},
		{"compare failed", &route.PushChanges{Unknown: "boom"}, []string{"plain", "web"}, route.ReasonPushChangesUnknown},
		{"unread", nil, []string{"plain", "web"}, route.ReasonPushChangesUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := r.Decide(buildPush(t, "refs/heads/main", pushOld, false), route.State{PushChanges: tc.changes},
				replay.Ledger{})
			expect(t, d, route.Act, "")
			if len(d.Families) != 1 {
				t.Fatalf("families %+v", d.Families)
			}
			expectFamily(t, d.Families[0], run.ImageBuildPush, route.Act, tc.reason)
			if got := built(t, d, "main"); !slices.Equal(got, tc.images) {
				t.Fatalf("built %v, want %v", got, tc.images)
			}
		})
	}
}

func TestPushBuildsEveryImageWithoutABefore(t *testing.T) {
	r := buildRouter(t)
	for name, tc := range map[string]struct {
		before  string
		created bool
		reason  string
	}{
		"created flag":     {pushOld, true, route.ReasonPushBranchCreated},
		"zero before":      {zeroSHA, false, route.ReasonPushBranchCreated},
		"malformed before": {"abc", false, route.ReasonPushChangesUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			ev, err := event.Parse(buildPush(t, "refs/heads/main", tc.before, tc.created))
			if err != nil {
				t.Fatal(err)
			}
			if r.Reads(ev).PushChanges {
				t.Fatal("reads the net change of a push with no before to compare with")
			}
			// Files that admit nothing: without a before they are not used.
			st := route.State{PushChanges: &route.PushChanges{Files: []string{"README.md"}}}
			d := r.Decide(buildPush(t, "refs/heads/main", tc.before, tc.created), st, replay.Ledger{})
			expectFamily(t, d.Families[0], run.ImageBuildPush, route.Act, tc.reason)
			if got := built(t, d, "main"); !slices.Equal(got, []string{"plain", "web"}) {
				t.Fatalf("built %v, want every image", got)
			}
		})
	}
}

func TestPushBuildsReads(t *testing.T) {
	r := buildRouter(t)
	cases := map[string]struct {
		ref  string
		want bool
	}{
		"web's branch":        {"refs/heads/main", true},
		"no image's branch":   {"refs/heads/dev", false},
		"a tag":               {"refs/tags/main", false},
		"release (web alone)": {"refs/heads/release", true},
	}
	for name, tc := range cases {
		ev, err := event.Parse(buildPush(t, tc.ref, pushOld, false))
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Reads(ev).PushChanges; got != tc.want {
			t.Errorf("%s: PushChanges = %v, want %v", name, got, tc.want)
		}
	}
	ev, _ := event.Parse(buildPush(t, "refs/heads/main", pushOld, false))
	if router().Reads(ev).PushChanges {
		t.Error("reads a push's net change with image builds off")
	}
}

func TestPushBuildsNothing(t *testing.T) {
	r := buildRouter(t)
	release := route.State{PushChanges: &route.PushChanges{Files: []string{"README.md"}}}
	cases := []struct {
		name    string
		d       event.Delivery
		st      route.State
		outcome route.Outcome
		reason  string
	}{
		{"no image of the branch", buildPush(t, "refs/heads/dev", pushOld, false), route.State{}, route.Ignore,
			route.ReasonPushNotMatched},
		{"patterns admit nothing", buildPush(t, "refs/heads/release", pushOld, false), release, route.Ignore,
			route.ReasonPushNotMatched},
		{"tag", buildPush(t, "refs/tags/v1", pushOld, false), route.State{}, route.Ignore, route.ReasonPushNotABranch},
		{"deleted", pushDelivery(t, pushRepo, "refs/heads/main", zeroSHA), route.State{}, route.Ignore,
			route.ReasonPushDeleted},
		{"other repository", pushDelivery(t, "sperano/dotfiles", "refs/heads/main", pushSHA), route.State{}, route.Ignore,
			route.ReasonNotRouted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := r.Decide(tc.d, tc.st, replay.Ledger{})
			expect(t, d, tc.outcome, tc.reason)
			if len(d.Families) != 0 {
				t.Fatalf("families %+v", d.Families)
			}
		})
	}
	// Image builds off: the catalogued repository is not routed.
	d := router().Decide(buildPush(t, "refs/heads/main", pushOld, false), route.State{}, replay.Ledger{})
	expect(t, d, route.Ignore, route.ReasonNotRouted)
}

func TestPushBuildsBesidePushTasks(t *testing.T) {
	r := buildRouter(t)
	r.Config.PushTasks = pushRouter(pushRule("web", "web/**")).Config.PushTasks
	st := route.State{PushChanges: &route.PushChanges{Files: []string{"README.md"}}}
	d := r.Decide(buildPush(t, "refs/heads/main", pushOld, false), st, replay.Ledger{})
	expect(t, d, route.Act, "")
	// The rule matches the payload's files; the images the net change.
	if len(d.Families) != 2 || d.Families[0].Family != run.PushTask {
		t.Fatalf("families %+v", d.Families)
	}
	if got := built(t, d, "main"); !slices.Equal(got, []string{"plain"}) {
		t.Fatalf("built %v, want [plain]", got)
	}
}

func TestPushBuildWithoutAPusher(t *testing.T) {
	r := buildRouter(t)
	body := map[string]any{"ref": "refs/heads/main", "before": pushOld, "after": pushSHA,
		"repository": map[string]any{"full_name": pushRepo}}
	d := r.Decide(signed(t, event.SourceGitHub, map[string]string{"X-GitHub-Event": "push", "X-GitHub-Delivery": "p2"}, body),
		route.State{PushChanges: &route.PushChanges{}}, replay.Ledger{})
	rq, err := buildrequest.FromAction(d.Families[0].Actions[0])
	if err != nil || rq.RequestedBy != "github:unknown" {
		t.Fatalf("request %+v, %v; want requested by github:unknown", rq, err)
	}
}

func manualRequest(t *testing.T, body any) event.Delivery {
	t.Helper()
	return signed(t, event.SourceImageBuild, nil, body)
}

func TestManualBuildQueuesTheRequest(t *testing.T) {
	d := buildRouter(t).Decide(manualRequest(t, map[string]string{"id": "req-1", "image": "tool",
		"environment": "lab", "ref": "v1", "requestedBy": "eric"}), route.State{}, replay.Ledger{})
	expect(t, d, route.Act, "")
	if len(d.Families) != 1 {
		t.Fatalf("families %+v", d.Families)
	}
	fd := d.Families[0]
	expectFamily(t, fd, run.ImageBuildManual, route.Act, "")
	want := buildrequest.Request{ID: "req-1", Image: "tool", Environment: "lab", Kind: "manual", Ref: "v1",
		RequestedBy: "eric", Source: "api"}.Action()
	if len(fd.Actions) != 1 || fd.Actions[0] != want || fd.Actions[0].Kind != action.QueueImageBuild {
		t.Fatalf("actions %+v, want %+v", fd.Actions, want)
	}
}

func TestManualBuildRecordsItsProblems(t *testing.T) {
	d := buildRouter(t).Decide(manualRequest(t, map[string]string{"id": "req-1", "image": "tool",
		"environment": "prod", "requestedBy": "eric"}), route.State{}, replay.Ledger{})
	expect(t, d, route.Reject, route.ReasonImageBuildInvalid)
	want := []string{`environment: image "tool" is not built for "prod"`, "ref: required"}
	if !slices.Equal(d.Problems, want) || len(d.Families) != 0 {
		t.Fatalf("problems %q, families %+v; want %q", d.Problems, d.Families, want)
	}
}

func TestManualBuildOffWithoutACatalogue(t *testing.T) {
	d := router().Decide(manualRequest(t, map[string]string{"id": "req-1"}), route.State{}, replay.Ledger{})
	expect(t, d, route.Ignore, route.ReasonImageBuildsOff)
}
