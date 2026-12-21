package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// buildCatalog has two images of sperano/gordon (the fixture's own
// task's project) and one of sperano/hollingsworth.
const buildCatalog = `{
  "gordon": {"repository": "sperano/gordon", "environment": "prod", "branches": ["main", "next"],
    "platforms": ["linux/arm64"]},
  "gordon-web": {"repository": "Sperano/Gordon", "environment": "lab", "branches": ["main"],
    "platforms": ["linux/arm64"]},
  "kelos-agent": {"repository": "sperano/hollingsworth", "environment": "prod", "branches": ["main"],
    "platforms": ["linux/arm64"]}
}`

// buildSHA is a full commit SHA.
const buildSHA = "0123456789abcdef0123456789abcdef01234567"

// fakeImageBuilds records the asks' build requests.
type fakeImageBuilds struct {
	// underway are the tasks with an ask under way; underwayErr fails
	// the read.
	underway    map[int64]bool
	underwayErr error
	// stored are the requests accepted, tasks their tasks; dup answers
	// every one a duplicate, err fails each.
	stored []buildrequest.Request
	tasks  []int64
	dup    bool
	err    error
}

func (f *fakeImageBuilds) AskUnderway(_ context.Context, task int64) (bool, error) {
	return f.underway[task], f.underwayErr
}

func (f *fakeImageBuilds) AcceptAskImageBuild(_ context.Context, r buildrequest.Request, task int64,
	_ buildrequest.Catalog) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	f.stored = append(f.stored, r)
	f.tasks = append(f.tasks, task)
	return f.dup, nil
}

// imageBuildFixture is the fixture whose own task (project gordon, of
// sperano/gordon) has an ask under way, with token as its token.
func imageBuildFixture(t *testing.T, token string) (*fixture, *fakeImageBuilds) {
	t.Helper()
	cat, err := buildcatalog.Load([]byte(buildCatalog))
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.token = token
	builds := &fakeImageBuilds{underway: map[int64]bool{ownTask: true}}
	repos := map[string]string{"gordon": "sperano/gordon"}
	f.server = New(keyring(t), Reads{Store: f.store, ImageBuilds: &ImageBuilds{Catalog: cat, Store: builds,
		Repository: func(p string) (string, bool) { r, ok := repos[p]; return r, ok }}}, "abc123",
		func(tool, result string) { f.observed = append(f.observed, tool+"/"+result) },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	n := 0
	f.server.newRequestID = func() string { n++; return fmt.Sprintf("r%d", n) }
	return f, builds
}

func submitted(t *testing.T, r toolResult) ImageBuildSubmitted {
	t.Helper()
	if r.IsError {
		t.Fatalf("error %+v", r.Content)
	}
	var s ImageBuildSubmitted
	if err := json.Unmarshal(r.StructuredContent, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// TestAskSubmitsItsProjectsImageBuild: an ask on a task of project
// gordon queues a manual build of gordon's image, requested by the ask,
// under an id derived from the call; the repeat of its request_id gets
// the same id.
func TestAskSubmitsItsProjectsImageBuild(t *testing.T) {
	f, builds := imageBuildFixture(t, askAsToken(t))
	got := submitted(t, f.call(ToolSubmitImageBuild, `{"image":"gordon","ref":"next","request_id":"b1"}`))
	id := askBuildID(ownTask, "b1", "gordon", "next")
	want := ImageBuildSubmitted{ID: id, Image: "gordon", Environment: "prod", Ref: "next",
		RequestedBy: "ask claude-opus on task 7", Status: ImageBuildQueued, Note: imageBuildNote}
	if got != want {
		t.Fatalf("answer %+v, want %+v", got, want)
	}
	req := buildrequest.Request{ID: id, Image: "gordon", Environment: "prod", Kind: buildrequest.KindManual,
		Ref: "next", RequestedBy: "ask claude-opus on task 7", Source: buildrequest.SourceAPI}
	if !reflect.DeepEqual(builds.stored, []buildrequest.Request{req}) || !reflect.DeepEqual(builds.tasks, []int64{ownTask}) {
		t.Fatalf("stored %+v of %v, want %+v of task 7", builds.stored, builds.tasks, req)
	}
	builds.dup = true
	again := submitted(t, f.call(ToolSubmitImageBuild, `{"image":"gordon","ref":"next","request_id":"b1"}`))
	if again.ID != id || again.Status != ImageBuildDuplicate {
		t.Errorf("repeat = %s %s, want %s duplicate", again.ID, again.Status, id)
	}
	if !slices.Equal(f.observed, []string{"submit_image_build/ok", "submit_image_build/ok"}) {
		t.Errorf("observed %v", f.observed)
	}
}

// TestAskBuildIDIsBoundedAndDerived: the id is a valid build request id,
// the same for the same call and distinct for another request_id,
// image, ref or task.
func TestAskBuildIDIsBoundedAndDerived(t *testing.T) {
	id := askBuildID(7, "b1", "gordon", "main")
	if !buildrequest.ValidID(id) || !strings.HasPrefix(id, "ask-") || len(id) != len("ask-")+askBuildIDHexLength {
		t.Fatalf("id %q is no ask build id", id)
	}
	if askBuildID(7, "b1", "gordon", "main") != id {
		t.Error("the same call got another id")
	}
	for _, other := range []string{askBuildID(8, "b1", "gordon", "main"), askBuildID(7, "b2", "gordon", "main"),
		askBuildID(7, "b1", "gordon-web", "main"), askBuildID(7, "b1", "gordon", "next")} {
		if other == id {
			t.Errorf("another call got id %q too", id)
		}
	}
}

// TestAskSubmitWithoutRequestIDGetsAFreshOne: a call without request_id
// gets Gordon's, so two such calls are two builds.
func TestAskSubmitWithoutRequestIDGetsAFreshOne(t *testing.T) {
	f, builds := imageBuildFixture(t, askAsToken(t))
	first := submitted(t, f.call(ToolSubmitImageBuild, `{"image":"gordon","ref":"main"}`))
	second := submitted(t, f.call(ToolSubmitImageBuild, `{"image":"gordon","ref":"main"}`))
	if first.ID != askBuildID(ownTask, "r1", "gordon", "main") || second.ID != askBuildID(ownTask, "r2", "gordon", "main") {
		t.Fatalf("ids %s, %s, want those of r1 and r2", first.ID, second.ID)
	}
	if len(builds.stored) != 2 {
		t.Fatalf("stored %d, want 2", len(builds.stored))
	}
}

// TestAskSubmitTakesAFullSHAAndAnImageOfTheSameRepository: a full commit
// SHA is a ref, and an image whose repository differs from the
// project's only in case is the project's own.
func TestAskSubmitTakesAFullSHAAndAnImageOfTheSameRepository(t *testing.T) {
	f, builds := imageBuildFixture(t, askAsToken(t))
	got := submitted(t, f.call(ToolSubmitImageBuild, `{"image":"gordon-web","ref":"`+buildSHA+`"}`))
	if got.Image != "gordon-web" || got.Environment != "lab" || got.Ref != buildSHA || len(builds.stored) != 1 {
		t.Fatalf("answer %+v with %d stored, want gordon-web lab at the SHA", got, len(builds.stored))
	}
}

// TestAskSubmitRefusals: another project's image, a call while no ask
// is under way and a project without a repository are refused, and
// none is stored.
func TestAskSubmitRefusals(t *testing.T) {
	cases := []struct {
		name, args string
		prep       func(*fixture, *fakeImageBuilds)
		want       string
	}{
		{"another project's image", `{"image":"kelos-agent","ref":"main"}`, nil,
			`image "kelos-agent" is built from sperano/hollingsworth, not from project "gordon"'s repository ` +
				"sperano/gordon: an ask builds only its project's own images"},
		{"no ask under way", `{"image":"gordon","ref":"main"}`,
			func(_ *fixture, b *fakeImageBuilds) { b.underway = nil },
			"no ask is under way on task 7: submit_image_build runs only during the owner's ask that requests the build"},
		{"project without repository", `{"image":"gordon","ref":"main"}`,
			func(f *fixture, _ *fakeImageBuilds) {
				r := f.store.rows[ownTask]
				r.Project = "notes"
				f.store.rows[ownTask] = r
			},
			`project "notes" has no repository: an ask builds only its project's own images`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, builds := imageBuildFixture(t, askAsToken(t))
			if c.prep != nil {
				c.prep(f, builds)
			}
			if got := f.callError(ToolSubmitImageBuild, c.args); got != c.want {
				t.Errorf("error %q, want %q", got, c.want)
			}
			if len(builds.stored) != 0 || !slices.Equal(f.observed, []string{"submit_image_build/refused"}) {
				t.Errorf("stored %+v, observed %v; want nothing stored, one refusal", builds.stored, f.observed)
			}
		})
	}
}

// TestAskSubmitInvalidArguments: an unknown image (the project's images
// listed), a ref that is neither a branch of the image nor a full SHA,
// and a bad request_id are invalid params.
func TestAskSubmitInvalidArguments(t *testing.T) {
	cases := map[string]string{
		`{"image":"nope","ref":"main"}`: `image "nope" is not in the catalogue; project "gordon"'s images: ` +
			"gordon, gordon-web",
		`{"image":"gordon","ref":"v1.2"}`: `ref "v1.2" is neither a branch image "gordon" is built from ` +
			"(main, next) nor a full commit SHA",
		`{"image":"gordon","ref":"0123456"}`: `ref "0123456" is neither a branch image "gordon" is built from ` +
			"(main, next) nor a full commit SHA",
		`{"image":"gordon","ref":"main","request_id":"a b"}`: "request_id must be 1 to 64 characters of " +
			"A-Z a-z 0-9 . _ : ~ -",
		`{"image":"gordon","ref":"main","environment":"prod"}`: `invalid arguments: json: unknown field "environment"`,
	}
	for args, want := range cases {
		f, builds := imageBuildFixture(t, askAsToken(t))
		a := f.rpc("tools/call", `{"name":"`+ToolSubmitImageBuild+`","arguments":`+args+`}`)
		if a.Error == nil || a.Error.Message != want {
			t.Errorf("%s: error %+v, want %q", args, a.Error, want)
		}
		if len(builds.stored) != 0 {
			t.Errorf("%s: stored %+v", args, builds.stored)
		}
	}
}

// TestAskSubmitUnknownImageOfAProjectWithoutImages lists none.
func TestAskSubmitUnknownImageOfAProjectWithoutImages(t *testing.T) {
	f, _ := imageBuildFixture(t, askAsToken(t))
	f.server.reads.ImageBuilds.Repository = func(string) (string, bool) { return "sperano/notes", true }
	a := f.rpc("tools/call", `{"name":"`+ToolSubmitImageBuild+`","arguments":{"image":"nope","ref":"main"}}`)
	if want := `image "nope" is not in the catalogue; project "gordon"'s images: none`; a.Error == nil ||
		a.Error.Message != want {
		t.Errorf("error %+v, want %q", a.Error, want)
	}
}

// TestAskSubmitStoreFailures: the store's limit refusal, a request it
// refuses as malformed and failed reads or writes each answer as such.
func TestAskSubmitStoreFailures(t *testing.T) {
	freesAt := time.Date(2026, 12, 21, 18, 0, 0, 0, time.UTC)
	limit := &store.AgentLimitError{Budget: store.AskBudget, Limit: store.LimitImageBuildsPerTask,
		Max: store.MaxAskImageBuildsPerTask, FreesAt: freesAt}
	cases := []struct {
		name   string
		prep   func(*fakeImageBuilds)
		result string
		want   string
	}{
		{"limit", func(b *fakeImageBuilds) { b.err = limit }, ResultRefused,
			"the ask limit of 10 image builds per task within 1h0m0s is reached; room frees up at " +
				"2026-12-21T18:00:00Z, retry then"},
		{"store down", func(b *fakeImageBuilds) { b.err = errors.New("down") }, ResultUnavailable,
			"inbox unavailable, retry later"},
		{"ask state down", func(b *fakeImageBuilds) { b.underwayErr = errors.New("down") }, ResultUnavailable,
			"ask state unavailable, retry later"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, builds := imageBuildFixture(t, askAsToken(t))
			c.prep(builds)
			if got := f.callError(ToolSubmitImageBuild, `{"image":"gordon","ref":"main"}`); got != c.want {
				t.Errorf("error %q, want %q", got, c.want)
			}
			if !slices.Equal(f.observed, []string{"submit_image_build/" + c.result}) {
				t.Errorf("observed %v, want %s", f.observed, c.result)
			}
		})
	}
	f, builds := imageBuildFixture(t, askAsToken(t))
	builds.err = fmt.Errorf("%w: ref: required; requestedBy: required", event.ErrMalformed)
	a := f.rpc("tools/call", `{"name":"`+ToolSubmitImageBuild+`","arguments":{"image":"gordon","ref":"main"}}`)
	if a.Error == nil || a.Error.Message != "ref: required; requestedBy: required" {
		t.Errorf("malformed: error %+v, want the store's problems", a.Error)
	}
}

// TestAskSubmitNeedsAnAskNamingItsAgentAndImageBuilds: an ask token
// without its agent is refused, a task token does not know the tool,
// and with image builds off the tool answers unavailable.
func TestAskSubmitNeedsAnAskNamingItsAgentAndImageBuilds(t *testing.T) {
	f, builds := imageBuildFixture(t, keyring(t).MintAsk(ownTask))
	if got := f.callError(ToolSubmitImageBuild, `{"image":"gordon","ref":"main"}`); got != errNotAsk {
		t.Errorf("ask without agent: %q, want %q", got, errNotAsk)
	}
	f.token = keyring(t).Mint(ownTask)
	a := f.rpc("tools/call", `{"name":"`+ToolSubmitImageBuild+`","arguments":{"image":"gordon","ref":"main"}}`)
	if a.Error == nil || a.Error.Message != "unknown tool: "+ToolSubmitImageBuild {
		t.Errorf("task token: %+v, want unknown tool", a.Error)
	}
	if len(builds.stored) != 0 {
		t.Errorf("stored %+v", builds.stored)
	}
	f.token = askAsToken(t)
	f.server.reads.ImageBuilds = nil
	if got := f.callError(ToolSubmitImageBuild, `{"image":"gordon","ref":"main"}`); got != errImageBuildsOff {
		t.Errorf("image builds off: %q, want %q", got, errImageBuildsOff)
	}
}

// TestSubmitImageBuildListedForAsksOnly: the ask token lists the tool,
// with its image and ref required; a task token's list does not.
func TestSubmitImageBuildListedForAsksOnly(t *testing.T) {
	tl := toolNamed(askToolList, ToolSubmitImageBuild)
	if req, _ := tl.InputSchema["required"].([]string); !slices.Equal(req, []string{"image", "ref"}) {
		t.Errorf("required %v, want image, ref", tl.InputSchema["required"])
	}
	if !strings.Contains(tl.Description, "only when the owner's ask in progress requests it") {
		t.Errorf("description %q does not say when it is sent", tl.Description)
	}
	if !strings.Contains(askInstructions, "submit_image_build") {
		t.Error("the ask instructions do not list submit_image_build")
	}
	if slices.ContainsFunc(toolList, func(t tool) bool { return t.Name == ToolSubmitImageBuild }) ||
		slices.ContainsFunc(workstationToolList, func(t tool) bool { return t.Name == ToolSubmitImageBuild }) {
		t.Error("a task or workstation token lists submit_image_build")
	}
}
