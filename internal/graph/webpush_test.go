package graph_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/graph"
	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// RFC 8291's example receiver: a P-256 point and a 16-byte secret.
const (
	pushP256dh = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	pushAuth   = "BTBZMqHH6r4Tts7J_aSIgg"
	pushKey    = "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"
)

// runPush runs query as the web app (forward auth) with the VAPID key.
func runPush(t *testing.T, s graph.Store, key, query string) answer {
	t.Helper()
	return runCaller(t, &graph.Resolver{Store: s, Routing: testRouting(), WebPushKey: key}, browser, query)
}

func subscribe(endpoint, p256dh, auth string) string {
	return fmt.Sprintf(`mutation { subscribeWebPush(endpoint: %q, p256dh: %q, auth: %q) }`, endpoint, p256dh, auth)
}

func TestWebPushKeyIsTheDeploymentsOrNull(t *testing.T) {
	wantData(t, runPush(t, &graphtest.Store{}, pushKey, `{ webPushKey }`), `{"webPushKey":"`+pushKey+`"}`)
	wantData(t, runPush(t, &graphtest.Store{}, "", `{ webPushKey }`), `{"webPushKey":null}`)
}

func TestSubscribeWebPushStoresAndRenews(t *testing.T) {
	s := &graphtest.Store{}
	wantData(t, runPush(t, s, pushKey, subscribe("https://push.example/a", pushP256dh, pushAuth)), `{"subscribeWebPush":true}`)
	renewed := pushAuth[:len(pushAuth)-1] + "A"
	wantData(t, runPush(t, s, pushKey, subscribe("https://push.example/a", pushP256dh, renewed)), `{"subscribeWebPush":true}`)
	want := []store.PushSubscription{{ID: 1, Endpoint: "https://push.example/a", P256dh: pushP256dh, Auth: renewed}}
	if !slices.Equal(s.PushSubs, want) {
		t.Fatalf("subscriptions = %+v, want %+v", s.PushSubs, want)
	}
}

func TestSubscribeWebPushRefusals(t *testing.T) {
	s := &graphtest.Store{}
	wantError(t, runPush(t, s, "", subscribe("https://push.example/a", pushP256dh, pushAuth)),
		graph.ErrWebPushOff.Error(), "null")
	wantError(t, runPush(t, s, pushKey, subscribe("http://push.example/a", pushP256dh, pushAuth)),
		"bad push subscription: invalid push subscription: the endpoint must be an https URL", "null")
	wantError(t, runPush(t, s, pushKey, subscribe("https://push.example/a", pushP256dh, "AA")),
		"bad push subscription: invalid push subscription: auth is not a base64url 16-byte secret", "null")
	if len(s.PushSubs) != 0 || s.Reads["SavePushSubscription"] != 0 {
		t.Fatalf("a refused subscription was stored: %+v", s.PushSubs)
	}
	for i := range store.MaxPushSubscriptions {
		s.PushSubs = append(s.PushSubs, store.PushSubscription{ID: int64(i + 1), Endpoint: fmt.Sprintf("https://push.example/%d", i)})
	}
	wantError(t, runPush(t, s, pushKey, subscribe("https://push.example/new", pushP256dh, pushAuth)),
		fmt.Sprintf("at most %d browsers may subscribe at once", store.MaxPushSubscriptions), "null")
}

// TestUnsubscribeWebPush: a stored endpoint is forgotten (true), an
// unknown one answers false, and web push off does not stop a browser
// leaving.
func TestUnsubscribeWebPush(t *testing.T) {
	s := &graphtest.Store{PushSubs: []store.PushSubscription{{ID: 1, Endpoint: "https://push.example/a"},
		{ID: 2, Endpoint: "https://push.example/b"}}}
	wantData(t, runPush(t, s, "", `mutation { unsubscribeWebPush(endpoint: "https://push.example/a") }`),
		`{"unsubscribeWebPush":true}`)
	wantData(t, runPush(t, s, pushKey, `mutation { unsubscribeWebPush(endpoint: "https://push.example/a") }`),
		`{"unsubscribeWebPush":false}`)
	if len(s.PushSubs) != 1 || s.PushSubs[0].ID != 2 {
		t.Fatalf("subscriptions = %+v, want b alone", s.PushSubs)
	}
}

// TestWebPushMutationsAreTheWebAppsAlone: a token caller (or none) can
// neither subscribe nor unsubscribe; it still reads the key.
func TestWebPushMutationsAreTheWebAppsAlone(t *testing.T) {
	s := &graphtest.Store{PushSubs: []store.PushSubscription{{ID: 1, Endpoint: "https://push.example/a"}}}
	r := &graph.Resolver{Store: s, Routing: testRouting(), WebPushKey: pushKey}
	for _, c := range []graph.Caller{native, {}} {
		wantError(t, runCaller(t, r, c, subscribe("https://push.example/b", pushP256dh, pushAuth)),
			graph.ErrForwardAuthOnly.Error(), "null")
		wantError(t, runCaller(t, r, c, `mutation { unsubscribeWebPush(endpoint: "https://push.example/a") }`),
			graph.ErrForwardAuthOnly.Error(), "null")
		wantData(t, runCaller(t, r, c, `{ webPushKey }`), `{"webPushKey":"`+pushKey+`"}`)
	}
	if len(s.PushSubs) != 1 || s.PushSubs[0].Endpoint != "https://push.example/a" {
		t.Fatalf("subscriptions = %+v, want a alone, untouched", s.PushSubs)
	}
}
