package buildrun

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/kelos/kelostest"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

const testTemplate = `{"apiVersion": "kelos.dev/v1alpha2", "kind": "Task",
  "metadata": {"labels": {"kelos.spe.quebec/profile": "image-build-runner"}},
  "spec": {"prompt": "request: {{.Request}} attempt: {{.Attempt}}", "worker": {"type": "opencode",
    "podOverrides": {"activeDeadlineSeconds": 3600}}}}`

const testDelay = 10 * time.Second

func testTemplateOf(t *testing.T) *buildtask.Template {
	t.Helper()
	tmpl, err := buildtask.ParseTemplate([]byte(testTemplate), testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	return tmpl
}

// testFlightTemplate is the TestFlight uploads' template: another
// prompt and deadline than testTemplate's.
const testFlightTemplate = `{"apiVersion": "kelos.dev/v1alpha2", "kind": "Task",
  "metadata": {"labels": {"kelos.spe.quebec/profile": "testflight-runner"}},
  "spec": {"prompt": "upload {{.Image}} at {{.Ref}}", "worker": {"type": "opencode",
    "podOverrides": {"activeDeadlineSeconds": 2400}}}}`

// testTemplates are both artifacts' templates.
func testTemplates(t *testing.T) buildtask.Templates {
	t.Helper()
	tf, err := buildtask.ParseTemplate([]byte(testFlightTemplate), testNamespace)
	if err != nil {
		t.Fatal(err)
	}
	return buildtask.Templates{Image: testTemplateOf(t), TestFlight: tf}
}

func kelosClient(t *testing.T) (*kelostest.Server, *kelos.Client) {
	t.Helper()
	srv := kelostest.New(testNamespace)
	t.Cleanup(srv.Close)
	return srv, &kelos.Client{BaseURL: srv.URL, Namespace: testNamespace, HTTP: srv.Client()}
}

func createOf(id string, attempt int, name string) action.Action {
	return action.BuildTask(action.CreateBuildTask, testNamespace, name, id, attempt)
}

func deleteOf(id string, attempt int, name string) action.Action {
	return action.BuildTask(action.DeleteBuildTask, testNamespace, name, id, attempt)
}

// ownedTask is a stored Task named name with owner's labels.
func ownedTask(name string, owner buildtask.Owner) kelos.Task {
	return kelos.Task{Metadata: kelos.Metadata{Name: name, Labels: owner.Labels()},
		Spec: kelos.Spec{Prompt: "p", Worker: &kelos.Worker{Type: "opencode"}}}
}

func TestCreatorCreatesTheTaskOfARunningAttempt(t *testing.T) {
	srv, k := kelosClient(t)
	c := Creator{Builds: newBuilds(runningBuild("m1", 1)), Kelos: k, Templates: testTemplates(t), Delay: testDelay}
	if err := c.Execute(context.Background(), createOf("m1", 1, testName)); err != nil {
		t.Fatal(err)
	}
	got, ok := srv.Task(testName)
	if !ok {
		t.Fatalf("no Task %s", testName)
	}
	want := map[string]string{"kelos.spe.quebec/profile": "image-build-runner", buildtask.LabelBuild: "m1",
		buildtask.LabelAttempt: "1"}
	if !maps.Equal(got.Metadata.Labels, want) || got.Spec.Prompt != "request: m1 attempt: 1" {
		t.Fatalf("created %+v %q", got.Metadata.Labels, got.Spec.Prompt)
	}
	if applied, err := c.Recover(context.Background(), createOf("m1", 1, testName)); !applied || err != nil {
		t.Fatalf("Recover = %v, %v; want applied", applied, err)
	}
}

// TestCreatorRendersATestFlightUploadFromItsTemplate: the Task name is
// the images' scheme, the content the TestFlight template's.
func TestCreatorRendersATestFlightUploadFromItsTemplate(t *testing.T) {
	srv, k := kelosClient(t)
	b := runningBuild("m1", 1)
	b.Artifact = store.BuildArtifactTestFlight
	c := Creator{Builds: newBuilds(b), Kelos: k, Templates: testTemplates(t), Delay: testDelay}
	if err := c.Execute(context.Background(), createOf("m1", 1, testName)); err != nil {
		t.Fatal(err)
	}
	got, ok := srv.Task(testName)
	if !ok {
		t.Fatalf("no Task %s", testName)
	}
	if p := got.Metadata.Labels["kelos.spe.quebec/profile"]; p != "testflight-runner" || got.Spec.Prompt != "upload app at main" {
		t.Fatalf("created profile %q prompt %q, want testflight-runner and the upload prompt", p, got.Spec.Prompt)
	}
}

// TestCreatorRefusesAnArtifactWithoutTemplate for good, creating nothing.
func TestCreatorRefusesAnArtifactWithoutTemplate(t *testing.T) {
	srv, k := kelosClient(t)
	b := runningBuild("m1", 1)
	b.Artifact = store.BuildArtifactTestFlight
	c := Creator{Builds: newBuilds(b), Kelos: k, Templates: buildtask.Templates{Image: testTemplateOf(t)}}
	err := c.Execute(context.Background(), createOf("m1", 1, testName))
	if !errors.Is(err, buildtask.ErrNoTemplate) || err.Error() != "permanent: no build task template for testflight builds" {
		t.Fatalf("Execute = %v, want a permanent ErrNoTemplate", err)
	}
	if _, ok := srv.Task(testName); ok {
		t.Fatalf("created Task %s", testName)
	}
}

// TestCreatorAdoptsItsOwnTask: a Task of that name with the build's and
// attempt's labels is the creation done; any other is refused.
func TestCreatorAdoptsItsOwnTask(t *testing.T) {
	for name, tc := range map[string]struct {
		owner buildtask.Owner
		want  string
	}{
		"same build and attempt": {buildtask.Owner{BuildID: "m1", Attempt: 1}, ""},
		"another attempt": {buildtask.Owner{BuildID: "m1", Attempt: 2},
			`permanent: task ` + testName + ` exists for build "m1" attempt "2", not "m1" attempt 1`},
		"another build": {buildtask.Owner{BuildID: "m2", Attempt: 1},
			`permanent: task ` + testName + ` exists for build "m2" attempt "1", not "m1" attempt 1`},
	} {
		t.Run(name, func(t *testing.T) {
			srv, k := kelosClient(t)
			srv.Put(ownedTask(testName, tc.owner))
			c := Creator{Builds: newBuilds(runningBuild("m1", 1)), Kelos: k, Templates: testTemplates(t)}
			err := c.Execute(context.Background(), createOf("m1", 1, testName))
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || err.Error() != tc.want) {
				t.Fatalf("Execute = %v, want %q", err, tc.want)
			}
			applied, rerr := c.Recover(context.Background(), createOf("m1", 1, testName))
			if applied != (tc.want == "") || rerr != nil {
				t.Fatalf("Recover = %v, %v", applied, rerr)
			}
		})
	}
}

// TestCreatorOnlyCreatesForARunningAttempt: a build that moved on cancels
// the creation, one queued again for the attempt defers it.
func TestCreatorOnlyCreatesForARunningAttempt(t *testing.T) {
	cancelled := runningBuild("m1", 1)
	cancelled.State = store.BuildCancelled
	retried := runningBuild("m1", 2)
	retried.State = store.BuildQueued
	requeued := runningBuild("m1", 1)
	requeued.State = store.BuildQueued
	for name, tc := range map[string]struct {
		builds    *fakeBuilds
		cancelled string
		deferred  bool
	}{
		"gone":      {newBuilds(), "cancelled: build m1 is gone", false},
		"cancelled": {newBuilds(cancelled), "cancelled: build m1 no longer runs attempt 1 (cancelled, attempt 1)", false},
		"retried":   {newBuilds(retried), "cancelled: build m1 no longer runs attempt 1 (queued, attempt 2)", false},
		"requeued":  {newBuilds(requeued), "", true},
	} {
		t.Run(name, func(t *testing.T) {
			srv, k := kelosClient(t)
			c := Creator{Builds: tc.builds, Kelos: k, Templates: testTemplates(t), Delay: testDelay}
			err := c.Execute(context.Background(), createOf("m1", 1, testName))
			switch {
			case tc.deferred:
				if !errors.Is(err, errQueuedAgain) || err.Error() != "deferred: "+errQueuedAgain.Error() {
					t.Fatalf("Execute = %v, want deferred", err)
				}
			case !outcome.IsCancelled(err) || err.Error() != tc.cancelled:
				t.Fatalf("Execute = %v, want %q", err, tc.cancelled)
			}
			if len(srv.Creates()) != 0 {
				t.Fatalf("created %d Tasks", len(srv.Creates()))
			}
		})
	}
}

func TestCreatorErrors(t *testing.T) {
	ctx := context.Background()
	t.Run("build read", func(t *testing.T) {
		_, k := kelosClient(t)
		builds := newBuilds(runningBuild("m1", 1))
		builds.err = errBoom
		err := Creator{Builds: builds, Kelos: k, Templates: testTemplates(t)}.Execute(ctx, createOf("m1", 1, testName))
		if err != errBoom {
			t.Fatalf("Execute = %v, want the read's error, retried", err)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		_, k := kelosClient(t)
		a := createOf("m1", 1, testName)
		a.Detail = "x"
		c := Creator{Builds: newBuilds(), Kelos: k, Templates: testTemplates(t)}
		if err := c.Execute(ctx, a); !outcome.IsPermanent(err) {
			t.Fatalf("Execute = %v, want permanent", err)
		}
		if _, err := c.Recover(ctx, a); !outcome.IsPermanent(err) {
			t.Fatalf("Recover = %v, want permanent", err)
		}
	})
	t.Run("another name", func(t *testing.T) {
		_, k := kelosClient(t)
		err := Creator{Builds: newBuilds(runningBuild("m1", 1)), Kelos: k, Templates: testTemplates(t)}.
			Execute(ctx, createOf("m1", 1, "img-other"))
		want := "permanent: build m1 attempt 1 renders Task " + testName + ", not img-other"
		if err == nil || err.Error() != want {
			t.Fatalf("Execute = %v, want %q", err, want)
		}
	})
	t.Run("admission refuses", func(t *testing.T) {
		srv, k := kelosClient(t)
		srv.Admit = func(kelos.Task) error { return errors.New("denied") }
		err := Creator{Builds: newBuilds(runningBuild("m1", 1)), Kelos: k, Templates: testTemplates(t)}.
			Execute(ctx, createOf("m1", 1, testName))
		if !outcome.IsPermanent(err) || !strings.Contains(err.Error(), "HTTP 422 Invalid: denied") {
			t.Fatalf("Execute = %v, want permanent 422", err)
		}
	})
	t.Run("server error", func(t *testing.T) {
		srv, k := kelosClient(t)
		srv.FailCreates(http.StatusServiceUnavailable)
		err := Creator{Builds: newBuilds(runningBuild("m1", 1)), Kelos: k, Templates: testTemplates(t)}.
			Execute(ctx, createOf("m1", 1, testName))
		if !outcome.IsAmbiguous(err) {
			t.Fatalf("Execute = %v, want ambiguous", err)
		}
	})
	t.Run("rate limited", func(t *testing.T) {
		srv, k := kelosClient(t)
		srv.FailCreates(http.StatusTooManyRequests)
		err := Creator{Builds: newBuilds(runningBuild("m1", 1)), Kelos: k, Templates: testTemplates(t)}.
			Execute(ctx, createOf("m1", 1, testName))
		if err == nil || outcome.IsAmbiguous(err) || outcome.IsPermanent(err) {
			t.Fatalf("Execute = %v, want a plain retry", err)
		}
	})
}

// TestCreatorRecoverOfNoTask: no Task of the name is a creation not
// made.
func TestCreatorRecoverOfNoTask(t *testing.T) {
	_, k := kelosClient(t)
	c := Creator{Builds: newBuilds(), Kelos: k, Templates: testTemplates(t)}
	if applied, err := c.Recover(context.Background(), createOf("m1", 1, testName)); applied || err != nil {
		t.Fatalf("Recover = %v, %v; want not applied", applied, err)
	}
}

func TestDeleterDeletesOnceTheBuildMovedOn(t *testing.T) {
	cancelled := runningBuild("m1", 1)
	cancelled.State = store.BuildCancelled
	retried := runningBuild("m1", 2)
	for name, builds := range map[string]*fakeBuilds{
		"cancelled": newBuilds(cancelled),
		"retried":   newBuilds(retried),
		"gone":      newBuilds(),
	} {
		t.Run(name, func(t *testing.T) {
			srv, k := kelosClient(t)
			srv.Put(ownedTask(testName, buildtask.Owner{BuildID: "m1", Attempt: 1}))
			d := Deleter{Builds: builds, Kelos: k, Delay: testDelay}
			if err := d.Execute(context.Background(), deleteOf("m1", 1, testName)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(srv.Deletes(), []string{testName}) {
				t.Fatalf("deletes %v", srv.Deletes())
			}
			if applied, err := d.Recover(context.Background(), deleteOf("m1", 1, testName)); !applied || err != nil {
				t.Fatalf("Recover = %v, %v; want applied", applied, err)
			}
		})
	}
}

// TestDeleterWaitsForTheBuildToMoveOn: a build still queued or running
// the attempt keeps its Task; the deletion is deferred.
func TestDeleterWaitsForTheBuildToMoveOn(t *testing.T) {
	requeued := runningBuild("m1", 1)
	requeued.State = store.BuildQueued
	for name, b := range map[string]store.ImageBuild{"running": runningBuild("m1", 1), "requeued": requeued} {
		t.Run(name, func(t *testing.T) {
			srv, k := kelosClient(t)
			srv.Put(ownedTask(testName, buildtask.Owner{BuildID: "m1", Attempt: 1}))
			err := Deleter{Builds: newBuilds(b), Kelos: k, Delay: testDelay}.Execute(context.Background(), deleteOf("m1", 1, testName))
			if !errors.Is(err, errStillRuns) || err.Error() != "deferred: "+errStillRuns.Error() {
				t.Fatalf("Execute = %v, want deferred", err)
			}
			if len(srv.Deletes()) != 0 {
				t.Fatalf("deletes %v", srv.Deletes())
			}
		})
	}
}

func TestDeleterOutcomes(t *testing.T) {
	ctx := context.Background()
	cancelled := runningBuild("m1", 1)
	cancelled.State = store.BuildCancelled
	t.Run("no Task", func(t *testing.T) {
		srv, k := kelosClient(t)
		d := Deleter{Builds: newBuilds(cancelled), Kelos: k}
		if err := d.Execute(ctx, deleteOf("m1", 1, testName)); err != nil || len(srv.Deletes()) != 0 {
			t.Fatalf("Execute = %v, deletes %v; want nothing to do", err, srv.Deletes())
		}
	})
	t.Run("another build's Task", func(t *testing.T) {
		srv, k := kelosClient(t)
		srv.Put(ownedTask(testName, buildtask.Owner{BuildID: "m2", Attempt: 1}))
		err := Deleter{Builds: newBuilds(cancelled), Kelos: k}.Execute(ctx, deleteOf("m1", 1, testName))
		if want := "permanent: task " + testName + " is not build m1 attempt 1's"; err == nil || err.Error() != want {
			t.Fatalf("Execute = %v, want %q", err, want)
		}
		if len(srv.Deletes()) != 0 {
			t.Fatalf("deletes %v", srv.Deletes())
		}
		if applied, err := (Deleter{Builds: newBuilds(), Kelos: k}).Recover(ctx, deleteOf("m1", 1, testName)); applied || err != nil {
			t.Fatalf("Recover = %v, %v; want not applied while a Task has the name", applied, err)
		}
	})
	t.Run("build read", func(t *testing.T) {
		_, k := kelosClient(t)
		builds := newBuilds(cancelled)
		builds.err = errBoom
		if err := (Deleter{Builds: builds, Kelos: k}).Execute(ctx, deleteOf("m1", 1, testName)); err != errBoom {
			t.Fatalf("Execute = %v, want the read's error", err)
		}
	})
	t.Run("malformed", func(t *testing.T) {
		_, k := kelosClient(t)
		a := deleteOf("m1", 1, testName)
		a.Value = ""
		d := Deleter{Builds: newBuilds(), Kelos: k}
		if err := d.Execute(ctx, a); !outcome.IsPermanent(err) {
			t.Fatalf("Execute = %v, want permanent", err)
		}
		if _, err := d.Recover(ctx, a); !outcome.IsPermanent(err) {
			t.Fatalf("Recover = %v, want permanent", err)
		}
	})
}
