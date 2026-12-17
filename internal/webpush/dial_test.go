package webpush

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublicOnlyRefusesAddressesNotPublic(t *testing.T) {
	for address, want := range map[string]error{
		"142.250.80.10:443":          nil,
		"[2607:f8b0:4004::200a]:443": nil,
		"127.0.0.1:443":              ErrNotPublic,
		"[::1]:443":                  ErrNotPublic,
		"10.96.0.1:443":              ErrNotPublic,
		"172.16.4.2:443":             ErrNotPublic,
		"192.168.1.5:443":            ErrNotPublic,
		"100.64.0.1:443":             ErrNotPublic,
		"169.254.169.254:443":        ErrNotPublic,
		"[fe80::1]:443":              ErrNotPublic,
		"[fd00::1]:443":              ErrNotPublic,
		"[::ffff:10.0.0.1]:443":      ErrNotPublic,
		"0.0.0.0:443":                ErrNotPublic,
		"224.0.0.1:443":              ErrNotPublic,
		"no-port":                    ErrNotPublic,
		"name.example:443":           ErrNotPublic,
	} {
		if err := publicOnly("tcp", address, nil); !errors.Is(err, want) || (want == nil && err != nil) {
			t.Errorf("publicOnly(%s) = %v, want %v", address, err, want)
		}
	}
}

// localhostTimeout bounds the test's request; the dial is refused at
// once.
const localhostTimeout = 5 * time.Second

// TestNewClientRefusesALoopbackEndpointUnsent: a name resolving to the
// loopback reaches no listener there, and the send is reported unsent.
func TestNewClientRefusesALoopbackEndpointUnsent(t *testing.T) {
	var reached atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Store(true) }))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	s := &Sender{Key: newKey(t), Subject: "mailto:o@example.com", HTTP: NewClient(localhostTimeout)}
	sub := rfcSubscription
	sub.Endpoint = "https://localhost:" + u.Port() + "/send/abc"
	_, err = s.Send(context.Background(), sub, Message{})
	if !errors.Is(err, errSend) || reached.Load() {
		t.Fatalf("Send to localhost = %v (reached %v), want errSend unreached", err, reached.Load())
	}
}

// TestNewClientUsesNoProxy: the worker reaches the push services
// directly, whatever proxy its environment names.
func TestNewClientUsesNoProxy(t *testing.T) {
	transport, ok := NewClient(time.Second).Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport = %T, want *http.Transport", NewClient(time.Second).Transport)
	}
	if transport.Proxy != nil {
		t.Fatal("Proxy is set, want none")
	}
}
