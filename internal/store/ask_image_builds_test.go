package store_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildcatalog"
	"github.com/sperano/gordon/internal/buildrequest"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// askBuildCatalog has one image, of sperano/gordon.
const askBuildCatalog = `{"gordon": {"repository": "sperano/gordon", "environment": "prod",
  "branches": ["main"], "platforms": ["linux/arm64"]}}`

func askBuildCat(t *testing.T) *buildcatalog.Catalog {
	t.Helper()
	c, err := buildcatalog.Load([]byte(askBuildCatalog))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// askBuild is a manual build request of gordon at main, id id, as an
// ask on task 5 sends it.
func askBuild(id string) buildrequest.Request {
	return buildrequest.Request{ID: id, Image: "gordon", Environment: "prod", Kind: buildrequest.KindManual,
		Ref: "main", RequestedBy: "ask claude-opus on task 5", Source: buildrequest.SourceAPI}
}

// TestAskUnderway: an ask on the task pending, running or ambiguous and
// not answered is under way; one answered, one dead-lettered and one
// on another task are not.
func TestAskUnderway(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	seedAskTask(t, dbURL)
	underway := func(task int64) bool {
		t.Helper()
		ok, err := ws.AskUnderway(ctx, task)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if underway(transcriptTask) {
		t.Fatal("under way with no ask")
	}
	seedTaskAsk(t, dbURL, action.AskSession, "ask-dead", "5/dead", store.ActionFailed, `{"task":5}`)
	seedTaskAsk(t, dbURL, action.AskSession, "ask-other", "6/cmd", store.ActionRunning, `{"task":6}`)
	if underway(transcriptTask) {
		t.Fatal("under way with a dead-lettered ask and another task's")
	}
	for _, state := range []string{store.ActionPending, store.ActionRunning, store.ActionAmbiguous} {
		value := "5/" + state
		seedTaskAsk(t, dbURL, action.AskSession, "ask-"+state, value, state, `{"task":5}`)
		if !underway(transcriptTask) {
			t.Fatalf("not under way with a %s ask", state)
		}
		if err := ws.RecordAskReply(ctx, askReply("ask/ask-"+state+"/"+value), nil); err != nil {
			t.Fatal(err)
		}
		if underway(transcriptTask) {
			t.Fatalf("under way once the %s ask is answered", state)
		}
	}
	if !underway(6) {
		t.Fatal("task 6's running ask is not under way")
	}
}

// TestAcceptAskImageBuild: the worker role stores an ask's build as an
// image-build row keyed by its body's digest and marked with the task,
// a second call with the same request is a duplicate, and the router
// decides the row as a signed request: the manual build requested by
// the ask.
func TestAcceptAskImageBuild(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	cat := askBuildCat(t)
	r := askBuild("ask-1")
	for i, want := range []bool{false, true} {
		dup, err := ws.AcceptAskImageBuild(ctx, r, transcriptTask, cat)
		if err != nil || dup != want {
			t.Fatalf("call %d: dup %v, %v; want %v", i, dup, err, want)
		}
	}
	body := `{"id":"ask-1","image":"gordon","environment":"prod","ref":"main","requestedBy":"ask claude-opus on task 5"}`
	var source, key string
	var headers map[string]string
	var stored []byte
	storetest.QueryRow(t, dbURL, `SELECT source, delivery_key, headers, body FROM inbox WHERE source = 'image-build'`, nil,
		&source, &key, &headers, &stored)
	wantHeaders := map[string]string{event.AskImageBuildHeader: "5"}
	if source != "image-build" || key != event.BodyDeliveryKey(event.SourceImageBuild, []byte(body)) ||
		!reflect.DeepEqual(headers, wantHeaders) || string(stored) != body {
		t.Fatalf("row %s %s %v %s, want the ask's image-build row", source, key, headers, stored)
	}
	router := route.Router{Config: profiletest.Defaults(), Builds: cat}
	dec := router.DecideAuthenticated(event.Delivery{Source: event.Source(source), Headers: headers, Body: stored},
		route.State{}, nil)
	if dec.Outcome != route.Act || len(dec.Families) != 1 || dec.Families[0].Family != run.ImageBuildManual ||
		len(dec.Families[0].Actions) != 1 {
		t.Fatalf("decision %+v, want one manual build", dec)
	}
	if got, err := buildrequest.FromAction(dec.Families[0].Actions[0]); err != nil || got != r {
		t.Fatalf("queued %+v, %v; want %+v", got, err, r)
	}
}

// askBuildKey is the inbox key of askBuild(id) sent by an ask on task.
func askBuildKey(t *testing.T, id string, task int64) string {
	t.Helper()
	d, err := store.AskImageBuild(askBuild(id), task, askBuildCat(t))
	if err != nil {
		t.Fatal(err)
	}
	return d.DeliveryKey
}

// TestAcceptAskImageBuildLimit: a task's asks store at most
// MaxAskImageBuildsPerTask builds within the window, room freeing when
// the oldest counted one leaves it; a duplicate is still answered,
// another task's asks keep their room, and a build older than the
// window no longer counts.
func TestAcceptAskImageBuildLimit(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	cat := askBuildCat(t)
	for i := range store.MaxAskImageBuildsPerTask {
		if _, err := ws.AcceptAskImageBuild(ctx, askBuild(fmt.Sprintf("ask-%d", i)), transcriptTask, cat); err != nil {
			t.Fatal(err)
		}
	}
	frees := ageRow(t, dbURL, askBuildKey(t, "ask-0", transcriptTask))
	_, err := ws.AcceptAskImageBuild(ctx, askBuild("ask-over"), transcriptTask, cat)
	wantLimit(t, err, store.AskBudget, store.LimitImageBuildsPerTask, store.MaxAskImageBuildsPerTask, frees)
	if dup, err := ws.AcceptAskImageBuild(ctx, askBuild("ask-0"), transcriptTask, cat); err != nil || !dup {
		t.Fatalf("a duplicate at the limit = %v, %v; want dup", dup, err)
	}
	if dup, err := ws.AcceptAskImageBuild(ctx, askBuild("ask-over"), 6, cat); err != nil || dup {
		t.Fatalf("another task's = %v, %v; want stored", dup, err)
	}
	storetest.Exec(t, dbURL, `UPDATE inbox SET received_at = now() - make_interval(secs => $2)
		WHERE delivery_key = $1`, askBuildKey(t, "ask-0", transcriptTask), (store.AgentCommandWindow + time.Minute).Seconds())
	if dup, err := ws.AcceptAskImageBuild(ctx, askBuild("ask-new"), transcriptTask, cat); err != nil || dup {
		t.Fatalf("once the oldest build left the window = %v, %v; want stored", dup, err)
	}
}

// TestAcceptAskImageBuildRefusesWhatTheRouterWould: a request the
// router would reject, its problems joined, or no manual api request,
// is never stored.
func TestAcceptAskImageBuildRefusesWhatTheRouterWould(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	unknown := askBuild("ask-1")
	unknown.Image = "nope"
	head := askBuild("ask-2")
	head.Kind = buildrequest.KindBranchHead
	push := askBuild("ask-3")
	push.Source = buildrequest.SourcePush
	unnamed := askBuild("ask-4")
	unnamed.Image, unnamed.RequestedBy = "nope", ""
	for _, c := range []struct {
		name string
		r    buildrequest.Request
		want string
	}{
		{"unknown image", unknown, `image: "nope" is not in the catalogue`},
		{"two problems", unnamed, `image: "nope" is not in the catalogue; requestedBy: required`},
		{"branch head", head, "an ask's build is a manual api request"},
		{"push", push, "an ask's build is a manual api request"},
	} {
		_, err := ws.AcceptAskImageBuild(ctx, c.r, transcriptTask, askBuildCat(t))
		if want := event.ErrMalformed.Error() + ": " + c.want; !errors.Is(err, event.ErrMalformed) || err.Error() != want {
			t.Errorf("%s: %v, want %q", c.name, err, want)
		}
	}
	var n int
	storetest.QueryRow(t, dbURL, `SELECT count(*) FROM inbox WHERE source = 'image-build'`, nil, &n)
	if n != 0 {
		t.Fatalf("%d rows stored, want none", n)
	}
}

// TestGrantWorkerInsertsOnlyAsksImageBuildRows: the worker role inserts
// no image-build row but an ask's: unmarked, synthetic, an agent
// command's or keyed otherwise, each is refused.
func TestGrantWorkerInsertsOnlyAsksImageBuildRows(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	ws := workerStore(t, owner, dbURL)
	d, err := store.AskImageBuild(askBuild("ask-1"), transcriptTask, askBuildCat(t))
	if err != nil {
		t.Fatal(err)
	}
	with := func(key string, headers map[string]string) store.Delivery {
		f := d
		f.DeliveryKey, f.Headers = key, headers
		return f
	}
	ask := map[string]string{event.AskImageBuildHeader: "5"}
	for name, f := range map[string]store.Delivery{
		"unmarked":  with(d.DeliveryKey, map[string]string{}),
		"synthetic": with(d.DeliveryKey, map[string]string{event.AskImageBuildHeader: "5", store.SyntheticHeader: "x"}),
		"agent command": with(d.DeliveryKey, map[string]string{event.AskImageBuildHeader: "5",
			event.AgentCommandHeader: "mcp"}),
		"other key": with("image-build/forged", ask),
	} {
		if _, err := ws.Enqueue(ctx, []store.Delivery{f}); !denied(err) {
			t.Errorf("worker insert of a %s image-build row = %v, want permission denied", name, err)
		}
	}
	if n, err := ws.Enqueue(ctx, []store.Delivery{d}); err != nil || n != 1 {
		t.Fatalf("worker insert of the ask's row = %d, %v; want stored", n, err)
	}
}
