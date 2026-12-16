package event_test

import (
	"encoding/json"
	"testing"

	"github.com/sperano/gordon/internal/event"
)

// TestSiblingResolvePayloadParsesBack: a speculative resolution's
// synthetic payload parses back to its pull request and sibling; the
// same body without the synthetic header carries no sibling.
func TestSiblingResolvePayloadParsesBack(t *testing.T) {
	pr := event.PullRequest{Repository: "sperano/vigie", Number: 4, State: "open", HeadRef: "kelos/vikunja-5",
		HeadSHA: "0123456789abcdef0123456789abcdef01234567"}
	raw, err := json.Marshal(event.SiblingResolvePayload(pr, event.SiblingResolve{Sibling: 9,
		SiblingHead: "89abcdef0123456789abcdef0123456789abcdef"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, synthetic := range []bool{true, false} {
		headers := map[string]string{event.GitHubEventHeader: event.GitHubEventPullRequest, event.GitHubDeliveryHeader: "g-1"}
		if synthetic {
			headers[event.SyntheticHeader] = "reconcile"
		}
		ev, err := event.ParseGitHub(event.Delivery{Source: event.SourceGitHub, Headers: headers, Body: raw})
		if err != nil {
			t.Fatal(err)
		}
		gh := ev.GitHub
		if ev.Action != event.ActionSiblingResolve || gh.PullRequest.Number != 4 || gh.PullRequest.HeadSHA != pr.HeadSHA {
			t.Errorf("parsed %s %+v", ev.Action, gh.PullRequest)
		}
		want := &event.SiblingResolve{Sibling: 9, SiblingHead: "89abcdef0123456789abcdef0123456789abcdef"}
		if synthetic && (gh.Resolve == nil || *gh.Resolve != *want) || !synthetic && gh.Resolve != nil {
			t.Errorf("synthetic %v: resolve %+v", synthetic, gh.Resolve)
		}
	}
}
