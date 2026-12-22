package route_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/auth"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile/profiletest"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

var key = []byte("route-test-key")

func router() route.Router {
	return route.Router{Config: profiletest.Defaults(), Keys: auth.Keys{
		event.SourceGitHub: key, event.SourceWikiComment: key, event.SourceImageBuild: key}}
}

func signed(t *testing.T, source event.Source, headers map[string]string, body any) event.Delivery {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	if source == event.SourceTask {
		// The task source signs nothing: its deliveries are the
		// worker's own (task.updated re-decisions), decided with
		// DecideAuthenticated.
		return event.Delivery{Source: source, Headers: headers, Body: raw}
	}
	h, v, err := auth.Sign(source, key, raw)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{h: v}
	for k, val := range headers {
		all[k] = val
	}
	return event.Delivery{Source: source, Headers: all, Body: raw}
}

// family returns the decision's only family decision.
func family(t *testing.T, d route.Decision) route.FamilyDecision {
	t.Helper()
	if len(d.Families) != 1 {
		t.Fatalf("%d families in %+v, want 1", len(d.Families), d)
	}
	return d.Families[0]
}

func expect(t *testing.T, d route.Decision, outcome route.Outcome, reason string) {
	t.Helper()
	if d.Outcome != outcome || d.Reason != reason {
		t.Errorf("decision %s/%q, want %s/%q", d.Outcome, d.Reason, outcome, reason)
	}
}

func expectFamily(t *testing.T, fd route.FamilyDecision, f run.Family, outcome route.Outcome, reason string) {
	t.Helper()
	if fd.Family != f || fd.Outcome != outcome || fd.Reason != reason {
		t.Errorf("family %s %s/%q, want %s %s/%q", fd.Family, fd.Outcome, fd.Reason, f, outcome, reason)
	}
}

func keys(actions []action.Action) []string {
	out := []string{}
	for _, a := range actions {
		out = append(out, a.Key)
	}
	return out
}

func TestMalformedAndUnsupported(t *testing.T) {
	r := router()
	bad := signed(t, event.SourceTask, nil, map[string]any{"event_name": "task.updated", "data": map[string]any{}})
	d := r.DecideAuthenticated(bad, route.State{}, replay.Ledger{})
	expect(t, d, route.Reject, route.ReasonMalformed)
	if d.Status != 400 {
		t.Errorf("status %d, want 400", d.Status)
	}
	other := signed(t, event.SourceTask, nil, map[string]any{"event_name": "project.updated", "data": map[string]any{"task": map[string]any{"id": 1}}})
	expect(t, r.DecideAuthenticated(other, route.State{}, replay.Ledger{}), route.Ignore, route.ReasonUnsupported)
	check := signed(t, event.SourceGitHub, map[string]string{event.GitHubEventHeader: "check_run", event.GitHubDeliveryHeader: "g"},
		map[string]any{"action": "completed", "repository": map[string]any{"full_name": "sperano/vigie"}})
	expect(t, r.Decide(check, route.State{}, replay.Ledger{}), route.Reject, route.ReasonMalformed)
	push := signed(t, event.SourceGitHub, map[string]string{event.GitHubEventHeader: "push", event.GitHubDeliveryHeader: "g"},
		map[string]any{"ref": "refs/heads/main", "repository": map[string]any{"full_name": "sperano/vigie"}})
	expect(t, r.Decide(push, route.State{}, replay.Ledger{}), route.Ignore, route.ReasonNotRouted)
	release := signed(t, event.SourceGitHub, map[string]string{event.GitHubEventHeader: "release", event.GitHubDeliveryHeader: "g"},
		map[string]any{"action": "published", "repository": map[string]any{"full_name": "sperano/vigie"}})
	expect(t, r.Decide(release, route.State{}, replay.Ledger{}), route.Ignore, route.ReasonUnsupported)
}

func TestDecideAuthenticatedSkipsOnlyTheSignature(t *testing.T) {
	r := route.Router{Config: profiletest.Defaults()}
	unsigned := event.Delivery{Source: event.SourceGitHub,
		Headers: map[string]string{event.GitHubEventHeader: "release", event.GitHubDeliveryHeader: "g"},
		Body:    []byte(`{"action":"published","repository":{"full_name":"sperano/vigie"}}`)}
	if d := r.Decide(unsigned, route.State{}, replay.Ledger{}); d.Outcome != route.Reject || d.Reason != "signature-missing" {
		t.Fatalf("Decide unsigned = %s/%s, want reject/signature-missing", d.Outcome, d.Reason)
	}
	d := r.DecideAuthenticated(unsigned, route.State{}, replay.Ledger{})
	if d.Outcome != route.Ignore || d.Reason != route.ReasonUnsupported {
		t.Fatalf("DecideAuthenticated = %+v, want the parsed ignore/unsupported", d)
	}
	other := event.Delivery{Source: "gitlab", Body: []byte(`{}`)}
	if d := r.DecideAuthenticated(other, route.State{}, replay.Ledger{}); d.Outcome != route.Ignore || d.Reason != route.ReasonUnsupported {
		t.Fatalf("DecideAuthenticated on an unknown source = %s/%s, want ignore/unsupported", d.Outcome, d.Reason)
	}
}

// TestVikunjaWebhookIsAnUnknownSource: Vikunja signs nothing Gordon
// accepts any more, so Decide refuses its delivery as an unknown
// source's (404), whatever the keys hold; so is a task update, which
// only Gordon queues, never a webhook.
func TestVikunjaWebhookIsAnUnknownSource(t *testing.T) {
	gordons := updated(t, task(5, 136, nil, "claude-opus"))
	webhook := gordons
	webhook.Source = "vikunja"
	for _, d := range []event.Delivery{webhook, gordons} {
		got := router().Decide(d, route.State{Task: fresh(5, 136, nil, "claude-opus")}, replay.Ledger{})
		if got.Outcome != route.Reject || got.Reason != "unknown-source" || got.Status != 404 || len(got.Families) != 0 {
			t.Fatalf("Decide(%s) = %+v, want reject/unknown-source 404 with no family", d.Source, got)
		}
	}
}

// TestTaskCreatedAndCommentUnsupported: a task.created (once Vikunja's
// auto-assign) and a task.comment.created (once a follow-up or a
// one-word command) are no task update, whatever the task and the
// comment: unsupported, no family, no action.
func TestTaskCreatedAndCommentUnsupported(t *testing.T) {
	st := route.State{Task: fresh(5, 136, nil, "claude-opus"), ParentsRead: true}
	for name, d := range map[string]event.Delivery{
		"task.created":          created(t, task(5, 136, nil)),
		"/gordon comment":       comment(t, task(5, 136, nil, "claude-opus"), 9, "<p>/gordon fix it</p>", "eric"),
		"one-word comment":      comment(t, task(5, 136, nil, "claude-opus"), 9, "<p>/gordon cancel</p>", "eric"),
		"comment of no request": comment(t, task(5, 136, nil, "claude-opus"), 9, "<p>rename it</p>", "eric"),
	} {
		t.Run(name, func(t *testing.T) {
			dec := router().DecideAuthenticated(d, st, replay.Ledger{})
			expect(t, dec, route.Ignore, route.ReasonUnsupported)
			if len(dec.Families) != 0 || dec.StatusChange != nil || len(dec.Requeue) != 0 {
				t.Fatalf("decision %+v, want nothing routed", dec)
			}
		})
	}
}

func TestOverallMatchesPrecedence(t *testing.T) {
	fams := []route.FamilyDecision{{Outcome: route.Duplicate}, {Outcome: route.Act}, {Outcome: route.Stale}}
	if got := route.Overall(fams); got != route.Act {
		t.Fatalf("Overall = %s, want act", got)
	}
	if got := route.Overall(nil); got != route.Ignore {
		t.Fatalf("Overall(nil) = %s, want ignore", got)
	}
}
