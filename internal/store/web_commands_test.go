package store_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

func webCommand(name event.CommandName, key string) event.Command {
	return event.Command{Key: event.WebKeyPrefix + key, Task: 101, Name: name}
}

func TestWebCommandRefusesWhatTheWebAppNeverSends(t *testing.T) {
	cancel := webCommand(event.CommandCancel, "k")
	unprefixed := webCommand(event.CommandStart, "k")
	unprefixed.Key = "k"
	chain := webCommand(event.CommandStart, "k")
	chain.Chain = 100
	agent := webCommand(event.CommandStart, "k")
	agent.Agent = "codex"
	for name, c := range map[string]event.Command{"cancel": cancel, "unprefixed key": unprefixed, "chain": chain,
		"agent": agent} {
		if _, err := store.WebCommand(c); !errors.Is(err, store.ErrNotWebCommand) {
			t.Errorf("WebCommand of a %s = %v, want ErrNotWebCommand", name, err)
		}
	}
	bad := webCommand(event.CommandStart, "a b")
	if _, err := store.WebCommand(bad); !errors.Is(err, event.ErrMalformed) {
		t.Errorf("WebCommand with a bad key = %v, want ErrMalformed", err)
	}
}

func TestWebCommandIsARoutableCommand(t *testing.T) {
	c := webCommand(event.CommandClose, "k")
	d, err := store.WebCommand(c)
	if err != nil {
		t.Fatal(err)
	}
	if d.Source != event.SourceCommand || d.Kind != event.CommandTask || d.DeliveryKey != "command/task/101/web-k" ||
		d.RequestKey != d.DeliveryKey || !reflect.DeepEqual(d.Headers, map[string]string{event.WebCommandHeader: "close"}) {
		t.Fatalf("WebCommand = %+v", d)
	}
	ev, err := event.Parse(event.Delivery{Source: d.Source, Headers: d.Headers, Body: d.Body})
	if err != nil || !reflect.DeepEqual(*ev.Command, c) {
		t.Fatalf("Parse = %+v, %v; want command %+v", ev.Command, err, c)
	}
}

func TestWebRoleStoresStartsAndCloses(t *testing.T) {
	owner, web, _ := webStore(t)
	for _, c := range []event.Command{webCommand(event.CommandStart, "s"), webCommand(event.CommandClose, "c")} {
		if key, dup, err := web.AcceptWebCommand(ctx, c); err != nil || dup || key != c.DeliveryKey() {
			t.Fatalf("web AcceptWebCommand(%s) = %q, %v, %v; want %q stored", c.Name, key, dup, err, c.DeliveryKey())
		}
	}
	again := webCommand(event.CommandClose, "s")
	if key, dup, err := web.AcceptWebCommand(ctx, again); err != nil || !dup || key != again.DeliveryKey() {
		t.Fatalf("web AcceptWebCommand of a sent key = %q, %v, %v; want a duplicate", key, dup, err)
	}
	items, err := owner.Claim(ctx, "w", 10, testTTL)
	if err != nil {
		t.Fatal(err)
	}
	var got []event.Command
	for _, it := range items {
		var c event.Command
		if err := json.Unmarshal(it.Body, &c); err != nil {
			t.Fatal(err)
		}
		got = append(got, c)
	}
	want := []event.Command{webCommand(event.CommandStart, "s"), webCommand(event.CommandClose, "c")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("inbox commands %+v, want %+v", got, want)
	}
}

// forgedWebRows are inbox rows the web role's insert policy refuses.
func forgedWebRows(t *testing.T) map[string]store.Delivery {
	t.Helper()
	start, err := store.WebCommand(webCommand(event.CommandStart, "k"))
	if err != nil {
		t.Fatal(err)
	}
	with := func(edit func(*store.Delivery)) store.Delivery {
		d := start
		d.Headers = map[string]string{event.WebCommandHeader: "start"}
		edit(&d)
		return d
	}
	body := func(c event.Command) []byte {
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	cancel := webCommand(event.CommandCancel, "k")
	chain := webCommand(event.CommandStart, "k")
	chain.Chain = 100
	return map[string]store.Delivery{
		"vikunja comment": delivery("forged-webhook"),
		"github source":   with(func(d *store.Delivery) { d.Source = event.SourceGitHub }),
		"unmarked start":  with(func(d *store.Delivery) { d.Headers = map[string]string{"X-Test": "1"} }),
		"cancel":          with(func(d *store.Delivery) { d.Body = body(cancel) }),
		"chained start":   with(func(d *store.Delivery) { d.Body = body(chain) }),
		"unprefixed key":  with(func(d *store.Delivery) { d.DeliveryKey = "command/task/101/k" }),
		"synthetic start": with(func(d *store.Delivery) { d.Headers[store.SyntheticHeader] = store.SyntheticStart }),
		"agent command":   with(func(d *store.Delivery) { d.Headers[event.AgentCommandHeader] = "1" }),
		"other kind":      with(func(d *store.Delivery) { d.Kind = event.VikunjaTaskCommentCreated }),
	}
}

// assertWebRestricted fails unless every forged row the web role
// inserts is refused.
func assertWebRestricted(t *testing.T, dbURL, web string) {
	t.Helper()
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, web, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	for name, d := range forgedWebRows(t) {
		if _, err := ws.Enqueue(ctx, []store.Delivery{d}); !denied(err) {
			t.Errorf("web %s insert of a %s row = %v, want permission denied", web, name, err)
		}
	}
}

func TestWebRoleInsertsOnlyWebCommands(t *testing.T) {
	_, _, dbURL, name := webRole(t)
	assertWebRestricted(t, dbURL, name)
}

// TestGrantWithoutAWebRoleKeepsTheWebInsertPolicy: a later Grant
// without GORDON_WEB_ROLE leaves the web role's insert check in place.
func TestGrantWithoutAWebRoleKeepsTheWebInsertPolicy(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	web, worker := role(t, dbURL), role(t, dbURL)
	for _, r := range []store.Roles{{Web: web}, {Worker: worker}, {}} {
		if err := owner.Grant(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	assertWebRestricted(t, dbURL, web)
	assertWorkerRestricted(t, dbURL, worker)
}

// TestGrantWorkerRoleReusedAsWebStoresCommands: a former worker granted
// the web mode leaves the worker insert policy, so its web commands are
// not refused by both checks at once.
func TestGrantWorkerRoleReusedAsWebStoresCommands(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	reused := role(t, dbURL)
	for _, r := range []store.Roles{{Worker: reused}, {Web: reused}} {
		if err := owner.Grant(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, reused, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	if _, dup, err := ws.AcceptWebCommand(ctx, webCommand(event.CommandStart, "k")); err != nil || dup {
		t.Fatalf("former worker's AcceptWebCommand = %v, %v; want a new row", dup, err)
	}
	assertWebRestricted(t, dbURL, reused)
}

// TestGrantWebRoleReusedAsWorkerQueuesSyntheticDeliveries: a former web
// role granted the worker mode leaves the web insert policy, so its
// synthetic deliveries are not refused by both checks at once.
func TestGrantWebRoleReusedAsWorkerQueuesSyntheticDeliveries(t *testing.T) {
	owner, dbURL := storetest.Open(t)
	reused := role(t, dbURL)
	for _, r := range []store.Roles{{Web: reused}, {Worker: reused}} {
		if err := owner.Grant(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := store.Open(ctx, storetest.WithUser(t, dbURL, reused, rolePassword))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	syn, err := store.TaskUpdate(7, 3, event.Synthetic{Reconcile: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := ws.Enqueue(ctx, []store.Delivery{syn}); err != nil || n != 1 {
		t.Fatalf("former web role's synthetic Enqueue = %d, %v; want 1 stored", n, err)
	}
	assertWorkerRestricted(t, dbURL, reused)
}
