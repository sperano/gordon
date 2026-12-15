package store_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/store"
	"github.com/sperano/gordon/internal/store/storetest"
)

// resolveKey is pull request 4's head head4 against PR 9's head sib1.
var resolveKey = store.ResolutionKey{Repository: prRepo, Number: 4, Head: "head4", Sibling: 9, SiblingHead: "sib1"}

// resolutionStore is the store as the worker's role sees it, granted,
// and the database's URL.
func resolutionStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	owner, dbURL := storetest.Open(t)
	return workerStore(t, owner, dbURL), dbURL
}

// TestStartResolutionOncePerPairOfHeads pins the start, as the worker:
// recorded once per pair of heads, pending, with one synthetic delivery
// under the conflict prefix that parses back to the resolution.
func TestStartResolutionOncePerPairOfHeads(t *testing.T) {
	s, dbURL := resolutionStore(t)
	pr := event.PullRequest{Repository: prRepo, Number: 4, HeadSHA: "head4", HeadRef: "kelos/vikunja-11", State: "open"}
	for i, want := range []bool{true, false} {
		if started, err := s.StartResolution(ctx, pr, 9, "sib1"); err != nil || started != want {
			t.Fatalf("start %d = %v, %v; want %v", i, started, err, want)
		}
	}
	res, err := s.Resolution(ctx, resolveKey)
	if err != nil || res != (route.Resolution{Head: "head4", Sibling: 9, SiblingHead: "sib1"}) {
		t.Errorf("Resolution = %+v, %v; want it pending", res, err)
	}
	keys := readinessQueued(t, dbURL)
	want := "github/delivery/gordon-conflict/resolve/sperano/vigie/4/head4/9/sib1"
	if !slices.Equal(keys, []string{want}) || resolveKey.DeliveryKey() != want {
		t.Fatalf("queued %v, want one %s", keys, want)
	}
	var headers map[string]string
	var body []byte
	storetest.QueryRow(t, dbURL, `SELECT headers, body FROM inbox WHERE delivery_key = $1`, []any{want}, &headers, &body)
	ev, err := event.Parse(event.Delivery{Source: event.SourceGitHub, Headers: headers, Body: body})
	if err != nil || ev.Action != event.ActionSiblingResolve || ev.GitHub.Resolve == nil ||
		*ev.GitHub.Resolve != (event.SiblingResolve{Sibling: 9, SiblingHead: "sib1"}) || ev.GitHub.PullRequest.HeadSHA != "head4" {
		t.Errorf("queued event %+v %+v, %v", ev, ev.GitHub, err)
	}
	if n, err := s.RunsInFlight(ctx, "pr-conflict", conflictPrefix); err != nil || n != 1 {
		t.Errorf("RunsInFlight = %d, %v; want the queued resolution counted", n, err)
	}
}

// TestSettleResolutionOnce pins the outcome: set once, a fallback
// queuing one readiness decision of the head, a replay none; reads keep
// the unsettled ones of any head and every one of the head read.
func TestSettleResolutionOnce(t *testing.T) {
	s, dbURL := resolutionStore(t)
	for _, h := range []string{"head4", "head3", "head2"} {
		pr := event.PullRequest{Repository: prRepo, Number: 4, HeadSHA: h, HeadRef: "kelos/vikunja-11"}
		if _, err := s.StartResolution(ctx, pr, 9, "sib1"); err != nil {
			t.Fatal(err)
		}
	}
	storetest.Exec(t, dbURL, `DELETE FROM inbox`)
	for i, c := range []struct {
		k       store.ResolutionKey
		outcome string
		want    bool
	}{
		{resolveKey, route.ResolveDiscarded, true},
		{resolveKey, route.ResolveReplayed, false},
		{store.ResolutionKey{Repository: prRepo, Number: 4, Head: "head3", Sibling: 9, SiblingHead: "sib1"}, route.ResolveReplayed, true},
		{store.ResolutionKey{Repository: prRepo, Number: 4, Head: "none", Sibling: 9, SiblingHead: "sib1"}, route.ResolveFailed, false},
	} {
		if settled, err := s.SettleResolution(ctx, c.k, "kelos/vikunja-11", c.outcome); err != nil || settled != c.want {
			t.Errorf("settle %d = %v, %v; want %v", i, settled, err, c.want)
		}
	}
	if keys := readinessQueued(t, dbURL); !slices.Equal(keys, []string{
		"github/delivery/gordon-readiness/sperano/vigie/4/head4/resolve/9/sib1/discarded"}) {
		t.Errorf("queued %v, want one readiness decision of the discarded head", keys)
	}
	got, err := s.Resolutions(ctx, prRepo, 4, "head4")
	want := []route.Resolution{{Head: "head2", Sibling: 9, SiblingHead: "sib1"},
		{Head: "head4", Sibling: 9, SiblingHead: "sib1", Outcome: route.ResolveDiscarded}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("Resolutions = %+v, %v; want %+v", got, err, want)
	}
	for head, want := range map[string]bool{"head2": true, "head4": false, "head3": false} {
		if pending, err := s.ResolutionPending(ctx, prRepo, 4, head); err != nil || pending != want {
			t.Errorf("ResolutionPending(%s) = %v, %v; want %v", head, pending, err, want)
		}
	}
}

// refusedWake is the readiness decision a refusal of resolveKey queues.
const refusedWake = "github/delivery/gordon-readiness/sperano/vigie/4/head4/resolve/9/sib1/failed"

// TestRefuseResolution: a refused start is recorded failed at once, with
// no run's delivery but one readiness decision of the head on its
// branch, and leaves a resolution already recorded as it is.
func TestRefuseResolution(t *testing.T) {
	s, dbURL := resolutionStore(t)
	if err := s.RefuseResolution(ctx, resolveKey, "kelos/vikunja-11"); err != nil {
		t.Fatal(err)
	}
	if keys := readinessQueued(t, dbURL); !slices.Equal(keys, []string{refusedWake}) {
		t.Fatalf("queued %v, want one readiness decision %s", keys, refusedWake)
	}
	var headers map[string]string
	var body []byte
	storetest.QueryRow(t, dbURL, `SELECT headers, body FROM inbox WHERE delivery_key = $1`, []any{refusedWake},
		&headers, &body)
	ev, err := event.Parse(event.Delivery{Source: event.SourceGitHub, Headers: headers, Body: body})
	if err != nil || ev.Action != event.ActionReadiness || ev.GitHub.PullRequest.HeadSHA != "head4" ||
		ev.GitHub.PullRequest.HeadRef != "kelos/vikunja-11" {
		t.Errorf("queued event %+v %+v, %v; want the head's readiness decision on its branch", ev, ev.GitHub, err)
	}
	if res, err := s.Resolution(ctx, resolveKey); err != nil || res.Outcome != route.ResolveFailed {
		t.Errorf("Resolution = %+v, %v; want failed", res, err)
	}
	pr := event.PullRequest{Repository: prRepo, Number: 4, HeadSHA: "head4"}
	if started, err := s.StartResolution(ctx, pr, 9, "sib1"); err != nil || started {
		t.Errorf("start after the refusal = %v, %v; want none", started, err)
	}
	other := resolveKey
	other.SiblingHead = "sib2"
	if _, err := s.StartResolution(ctx, event.PullRequest{Repository: prRepo, Number: 4, HeadSHA: "head4"}, 9, "sib2"); err != nil {
		t.Fatal(err)
	}
	if err := s.RefuseResolution(ctx, other, "kelos/vikunja-11"); err != nil {
		t.Fatal(err)
	}
	if res, err := s.Resolution(ctx, other); err != nil || res.Outcome != "" {
		t.Errorf("Resolution = %+v, %v; want the started one still pending", res, err)
	}
	if keys := readinessQueued(t, dbURL); !slices.Equal(keys, []string{other.DeliveryKey(), refusedWake}) {
		t.Errorf("queued %v, want only the started one's delivery added", keys)
	}
	if _, err := s.Resolution(ctx, store.ResolutionKey{Repository: prRepo, Number: 5}); err != store.ErrNoResolution {
		t.Errorf("unknown resolution: %v, want ErrNoResolution", err)
	}
}

// seedResolveRun stores a pr-conflict run of the resolution: pull request
// pr's head against sibHead, in state and phase.
func seedResolveRun(t *testing.T, dbURL, name string, pr int, head, sibHead, state, phase string) {
	t.Helper()
	inbox := seedInboxRow(t, dbURL, "seed/"+name)
	storetest.Exec(t, dbURL, `INSERT INTO runs (name, family, request_key, inbox_id, identity, profile, state, phase)
		VALUES ($1, 'pr-conflict', 'r', $2, jsonb_build_object('pr', $3::int, 'head_sha', $4::text,
		'sibling_head', $5::text), '{}', $6, $7)`, name, inbox, pr, head, sibHead, state, phase)
}

// TestResolveRunOf: the resolution's newest run with its state and
// phase, whether its delivery is still queued; another pull request's,
// head's or sibling head's runs are not its.
func TestResolveRunOf(t *testing.T) {
	s, dbURL := resolutionStore(t)
	if r, err := s.ResolveRunOf(ctx, resolveKey); err != nil || r != (store.ResolveRun{}) {
		t.Fatalf("no run = %+v, %v", r, err)
	}
	if _, err := s.StartResolution(ctx, event.PullRequest{Repository: prRepo, Number: 4, HeadSHA: "head4"}, 9, "sib1"); err != nil {
		t.Fatal(err)
	}
	if r, err := s.ResolveRunOf(ctx, resolveKey); err != nil || r != (store.ResolveRun{Queued: true}) {
		t.Errorf("queued = %+v, %v", r, err)
	}
	storetest.Exec(t, dbURL, `UPDATE inbox SET state = 'done' WHERE delivery_key = $1`, resolveKey.DeliveryKey())
	seedResolveRun(t, dbURL, "first", 4, "head4", "sib1", store.RunFinished, "Failed")
	storetest.Exec(t, dbURL, `UPDATE runs SET created_at = now() - interval '1 hour' WHERE name = 'first'`)
	seedResolveRun(t, dbURL, "first-retry1", 4, "head4", "sib1", store.RunFinished, "Succeeded")
	// Newer than the resolution's own runs: only the identity filters
	// keep them out.
	seedResolveRun(t, dbURL, "other-pr", 5, "head4", "sib1", "active", "Running")
	seedResolveRun(t, dbURL, "other-head", 4, "head5", "sib1", "active", "Running")
	seedResolveRun(t, dbURL, "other-sibling", 4, "head4", "sib2", "active", "Running")
	storetest.Exec(t, dbURL, `UPDATE runs SET created_at = now() + interval '1 hour' WHERE name LIKE 'other-%'`)
	want := store.ResolveRun{Found: true, State: store.RunFinished, Phase: "Succeeded"}
	if r, err := s.ResolveRunOf(ctx, resolveKey); err != nil || r != want {
		t.Errorf("ResolveRunOf = %+v, %v; want %+v", r, err, want)
	}
}
