package buildrun

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildtask"
	"github.com/sperano/gordon/internal/store"
)

// testName is the Task of build m1 of image app at attempt 1 (sha256 of
// "app\0m1\01").
const testName = "img-app-m1-a30b7f13"

func runningBuild(id string, attempt int) store.ImageBuild {
	return store.ImageBuild{ID: id, Image: "app", Environment: "prod", Kind: store.BuildManual, Ref: "main",
		State: store.BuildRunning, Attempt: attempt}
}

// imageTemplates has a template for the images only: For checks only
// that there is one.
var imageTemplates = buildtask.Templates{Image: &buildtask.Template{}}

func TestStartQueuesTheCreation(t *testing.T) {
	q := &fakeQueue{}
	task, err := Runner{Queue: q, Namespace: testNamespace, Templates: imageTemplates}.Start(context.Background(), runningBuild("m1", 1))
	if err != nil || task.Name != testName || task.UID != "" {
		t.Fatalf("Start = %+v, %v; want %s and no UID", task, err, testName)
	}
	if want := []string{"create-build-task:kelos/kelos-agents/" + testName + ":m1:1"}; !slices.Equal(q.keys(), want) {
		t.Fatalf("queued %v, want %v", q.keys(), want)
	}
}

func TestStartRefusals(t *testing.T) {
	q := &fakeQueue{}
	b := runningBuild("m1", 1)
	b.Image = "my_app"
	if _, err := (Runner{Queue: q, Namespace: testNamespace, Templates: imageTemplates}).Start(context.Background(), b); err == nil ||
		err.Error() != `task name "img-my_app-m1-be86c8e9" is not a DNS label` {
		t.Fatalf("Start = %v", err)
	}
	q.err = errBoom
	_, err := Runner{Queue: q, Namespace: testNamespace, Templates: imageTemplates}.Start(context.Background(), runningBuild("m1", 1))
	if !errors.Is(err, errBoom) || err.Error() != "queue the creation of "+testName+": boom" {
		t.Fatalf("Start = %v", err)
	}
	if len(q.keys()) != 0 {
		t.Fatalf("queued %v", q.keys())
	}
}

// TestStartRefusesAnArtifactWithoutTemplate: the scheduler then puts the
// build back to queued with the error as its reason, and nothing is
// queued.
func TestStartRefusesAnArtifactWithoutTemplate(t *testing.T) {
	q := &fakeQueue{}
	b := runningBuild("m1", 1)
	b.Artifact = store.BuildArtifactTestFlight
	_, err := Runner{Queue: q, Namespace: testNamespace, Templates: imageTemplates}.Start(context.Background(), b)
	if !errors.Is(err, buildtask.ErrNoTemplate) || err.Error() != "no build task template for testflight builds" {
		t.Fatalf("Start = %v, want ErrNoTemplate for testflight", err)
	}
	if len(q.keys()) != 0 {
		t.Fatalf("queued %v", q.keys())
	}
	b.Artifact = ""
	_, err = Runner{Queue: q, Namespace: testNamespace,
		Templates: buildtask.Templates{TestFlight: &buildtask.Template{}}}.Start(context.Background(), b)
	if err == nil || err.Error() != "no build task template for image builds" {
		t.Fatalf("Start of an image = %v, want ErrNoTemplate for image", err)
	}
}

// TestStopQueuesTheDeletionAfterTheCreation: the deletion waits for the
// attempt's creation, so a Task never comes back after it.
func TestStopQueuesTheDeletionAfterTheCreation(t *testing.T) {
	q := &fakeQueue{}
	r := Runner{Queue: q, Namespace: testNamespace, Templates: imageTemplates}
	if err := r.Stop(context.Background(), runningBuild("m1", 1), testName); err != nil {
		t.Fatal(err)
	}
	if len(q.actions) != 1 {
		t.Fatalf("queued %v", q.keys())
	}
	got := q.actions[0]
	want := action.BuildTask(action.DeleteBuildTask, testNamespace, testName, "m1", 1)
	want.After = "create-build-task:kelos/kelos-agents/" + testName + ":m1:1"
	if got != want {
		t.Fatalf("queued %+v, want %+v", got, want)
	}
	q.err = errBoom
	if err := r.Stop(context.Background(), runningBuild("m1", 1), testName); !errors.Is(err, errBoom) ||
		err.Error() != "queue the deletion of "+testName+": boom" {
		t.Fatalf("Stop = %v", err)
	}
}

func TestParseActionRefusesMalformedActions(t *testing.T) {
	good := action.BuildTask(action.CreateBuildTask, testNamespace, testName, "m1", 2)
	ref, err := parseAction(good, action.CreateBuildTask)
	if err != nil || ref.name != testName || ref.BuildID != "m1" || ref.Attempt != 2 {
		t.Fatalf("parseAction = %+v, %v", ref, err)
	}
	cases := map[string]func(a *action.Action){
		"other kind":     func(a *action.Action) { a.Kind = action.DeleteBuildTask },
		"other provider": func(a *action.Action) { a.Target = "github/x/y" },
		"no name":        func(a *action.Action) { a.Target = "kelos/kelos-agents/" },
		"no namespace":   func(a *action.Action) { a.Target = "kelos//" + testName },
		"nested name":    func(a *action.Action) { a.Target = "kelos/kelos-agents/a/b" },
		"no build":       func(a *action.Action) { a.Value = "" },
		"no attempt":     func(a *action.Action) { a.Detail = "" },
		"attempt zero":   func(a *action.Action) { a.Detail = "0" },
	}
	for name, change := range cases {
		a := good
		change(&a)
		if _, err := parseAction(a, action.CreateBuildTask); err == nil ||
			err.Error() != `malformed create-build-task action "`+good.Key+`"` {
			t.Errorf("%s: parseAction = %v", name, err)
		}
	}
}
