package webpush

import (
	"context"
	"crypto/ecdh"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// pushService is a fake push service: it answers each request with
// status (and Location), recording the requests and their bodies.
type pushService struct {
	status   int
	location string
	err      error
	requests []*http.Request
	bodies   [][]byte
}

func (p *pushService) RoundTrip(r *http.Request) (*http.Response, error) {
	if p.err != nil {
		return nil, p.err
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	p.requests, p.bodies = append(p.requests, r), append(p.bodies, body)
	h := http.Header{}
	if p.location != "" {
		h.Set("Location", p.location)
	}
	return &http.Response{StatusCode: p.status, Header: h, Body: io.NopCloser(strings.NewReader("answer")), Request: r}, nil
}

var sendNow = time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)

func sender(t *testing.T, p *pushService) *Sender {
	t.Helper()
	return &Sender{Key: newKey(t), Subject: "mailto:o@example.com", HTTP: &http.Client{Transport: p},
		Now: func() time.Time { return sendNow }}
}

// rfcSubscription is RFC 8291's receiver at a push endpoint.
var rfcSubscription = Subscription{Endpoint: "https://push.example.net/send/abc", P256dh: rfcUAPublic, Auth: rfcAuth}

// TestSendPostsTheEncryptedMessage: the receiver opens the body to the
// payload, and the request carries the VAPID token and the headers.
func TestSendPostsTheEncryptedMessage(t *testing.T) {
	p := &pushService{status: http.StatusCreated}
	s := sender(t, p)
	res, err := s.Send(context.Background(), rfcSubscription, Message{Payload: []byte(`{"title":"x"}`), Topic: "task-7"})
	if err != nil || res != Delivered {
		t.Fatalf("Send = %v, %v; want Delivered", res, err)
	}
	if len(p.requests) != 1 {
		t.Fatalf("%d requests, want 1", len(p.requests))
	}
	r := p.requests[0]
	if r.Method != http.MethodPost || r.URL.String() != rfcSubscription.Endpoint {
		t.Errorf("request = %s %s", r.Method, r.URL)
	}
	want := map[string]string{"Content-Encoding": "aes128gcm", "Content-Type": "application/octet-stream",
		"Ttl": "86400", "Urgency": "high", "Topic": "task-7"}
	for k, v := range want {
		if got := r.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	wantAuth, err := authorization(rfcSubscription.Endpoint, s.Subject, s.Key, sendNow)
	if err != nil {
		t.Fatal(err)
	}
	// ES256 signatures are randomized: compare all but the signature.
	if got := r.Header.Get("Authorization"); vapidPrefix(got) != vapidPrefix(wantAuth) {
		t.Errorf("Authorization = %q, want the token of %q", got, wantAuth)
	}
	ua, err := ecdh.P256().NewPrivateKey(b64(t, rfcUAPrivate))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := decrypt(p.bodies[0], ua, b64(t, rfcAuth))
	if err != nil || string(plain) != `{"title":"x"}` {
		t.Fatalf("the receiver reads %q, %v", plain, err)
	}
}

// vapidPrefix is an Authorization header without its signature: the
// header and claims, and the key.
func vapidPrefix(h string) string {
	token, key, _ := strings.Cut(h, ", k=")
	if i := strings.LastIndex(token, "."); i >= 0 {
		token = token[:i]
	}
	return token + "|" + key
}

func TestSendWithoutTopicSetsNone(t *testing.T) {
	p := &pushService{status: http.StatusCreated}
	if _, err := sender(t, p).Send(context.Background(), rfcSubscription, Message{Payload: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.requests[0].Header["Topic"]; ok {
		t.Fatal("a message without topic sent a Topic header")
	}
}

func TestSendAnswers(t *testing.T) {
	for status, want := range map[int]Result{http.StatusCreated: Delivered, http.StatusOK: Delivered,
		http.StatusNotFound: Gone, http.StatusGone: Gone} {
		res, err := sender(t, &pushService{status: status}).Send(context.Background(), rfcSubscription, Message{})
		if err != nil || res != want {
			t.Errorf("HTTP %d: Send = %v, %v; want %v", status, res, err, want)
		}
	}
	for _, status := range []int{http.StatusBadRequest, http.StatusForbidden, http.StatusTooManyRequests,
		http.StatusInternalServerError} {
		_, err := sender(t, &pushService{status: status}).Send(context.Background(), rfcSubscription, Message{})
		if err == nil || err.Error() != "web push: HTTP "+strconv.Itoa(status) {
			t.Errorf("HTTP %d: Send = %v", status, err)
		}
	}
}

// TestSendFollowsNoRedirect: a redirect would carry the token to
// another host; it is an answer the sender refuses.
func TestSendFollowsNoRedirect(t *testing.T) {
	p := &pushService{status: http.StatusFound, location: "https://elsewhere.example/"}
	_, err := sender(t, p).Send(context.Background(), rfcSubscription, Message{})
	if err == nil || err.Error() != "web push: HTTP 302" || len(p.requests) != 1 {
		t.Fatalf("Send = %v after %d requests, want HTTP 302 after 1", err, len(p.requests))
	}
}

// TestSendTellsAnUnsentRequestFromAnUnconfirmedOne: a failed dial is a
// request never sent; any later failure may follow its delivery. Neither
// error names the endpoint, a capability URL.
func TestSendTellsAnUnsentRequestFromAnUnconfirmedOne(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want error
	}{
		"dial":    {&net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connect push.example.net/send/abc: refused")}, errSend},
		"read":    {&net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset push.example.net/send/abc")}, ErrUnconfirmed},
		"timeout": {errors.New("push.example.net/send/abc: context deadline exceeded"), ErrUnconfirmed},
	} {
		_, err := sender(t, &pushService{err: tc.err}).Send(context.Background(), rfcSubscription, Message{})
		if err != tc.want || strings.Contains(err.Error(), "abc") {
			t.Errorf("%s: Send = %v, want %v", name, err, tc.want)
		}
	}
}

func TestSendRefusesWithoutConfiguration(t *testing.T) {
	for name, s := range map[string]*Sender{"nil": nil, "no key": {Subject: "mailto:o@x", HTTP: http.DefaultClient},
		"no subject": {Key: newKey(t), HTTP: http.DefaultClient}, "no client": {Key: newKey(t), Subject: "mailto:o@x"}} {
		if _, err := s.Send(context.Background(), rfcSubscription, Message{}); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: Send = %v, want ErrConfig", name, err)
		}
	}
}

func TestSendRefusesABadSubscriptionUnsent(t *testing.T) {
	p := &pushService{status: http.StatusCreated}
	bad := rfcSubscription
	bad.Endpoint = "https://10.0.0.1/x"
	if _, err := sender(t, p).Send(context.Background(), bad, Message{}); !errors.Is(err, ErrSubscription) {
		t.Fatalf("Send = %v, want ErrSubscription", err)
	}
	bad = rfcSubscription
	bad.Auth = "AA"
	if _, err := sender(t, p).Send(context.Background(), bad, Message{}); !errors.Is(err, ErrSubscription) {
		t.Fatalf("Send = %v, want ErrSubscription", err)
	}
	if _, err := sender(t, p).Send(context.Background(), rfcSubscription,
		Message{Payload: make([]byte, MaxPayload+1)}); !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("Send = %v, want ErrPayloadTooLarge", err)
	}
	if len(p.requests) != 0 {
		t.Fatalf("%d requests sent, want none", len(p.requests))
	}
}
