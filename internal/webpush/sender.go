package webpush

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

// TTL is how long a push service keeps a message for a device that is
// offline: past a day, the bell has it anyway.
const TTL = 24 * time.Hour

// Urgency is every message's: each one asks the owner to act.
const Urgency = "high"

// maxDrain bounds the answer body read before closing, so the
// connection can be reused without reading an unbounded body.
const maxDrain = 4096

// Result is what a push service did with a message it answered.
type Result int

const (
	// Delivered is a message the push service accepted.
	Delivered Result = iota + 1
	// Gone is a subscription the push service no longer knows (404 or
	// 410): the browser unsubscribed or the subscription expired.
	Gone
)

// Message is one notification for one subscription: the plaintext the
// service worker reads, and the topic under which the push service
// replaces an earlier message not yet delivered.
type Message struct {
	Payload []byte
	Topic   string
}

// Sender sends messages to push services, signed with Gordon's VAPID
// key.
type Sender struct {
	Key *ecdsa.PrivateKey
	// Subject is the VAPID contact, a mailto: or https: URL.
	Subject string
	HTTP    *http.Client
	// Now is the clock of the VAPID token; nil is time.Now.
	Now func() time.Time
}

// errSend is a request that never left: no connection was made (the
// name did not resolve, the address is not public, the push service
// refused it). The transport's error is dropped, here and in
// ErrUnconfirmed: a url.Error carries the endpoint, a capability URL.
var errSend = errors.New("web push: request not sent")

// ErrUnconfirmed is a request that got no answer once connected: the
// push service may have taken the message, so it is not sent again.
var ErrUnconfirmed = errors.New("web push: request sent, no answer")

// ErrConfig is a sender without its key, subject or client.
var ErrConfig = errors.New("web push is not configured")

func (s *Sender) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Send encrypts m for sub and posts it to sub's endpoint, never
// following a redirect.
func (s *Sender) Send(ctx context.Context, sub Subscription, m Message) (Result, error) {
	if s == nil || s.Key == nil || s.Subject == "" || s.HTTP == nil {
		return 0, ErrConfig
	}
	req, err := s.request(ctx, sub, m)
	if err != nil {
		return 0, err
	}
	client := *s.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		if notSent(err) {
			return 0, errSend
		}
		return 0, ErrUnconfirmed
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrain))
	resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return Gone, nil
	case resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices:
		return 0, fmt.Errorf("web push: HTTP %d", resp.StatusCode)
	}
	return Delivered, nil
}

// notSent reports a transport error from before any connection: a
// failed dial. Anything later (a TLS handshake, a timeout, a reset) may
// come after the push service read the request.
func notSent(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// request is the push request of m for sub: its body encrypted with a
// fresh key and salt, its Authorization a fresh VAPID token.
func (s *Sender) request(ctx context.Context, sub Subscription, m Message) (*http.Request, error) {
	if err := validEndpoint(sub.Endpoint); err != nil {
		return nil, err
	}
	r, err := sub.receiver()
	if err != nil {
		return nil, err
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, saltBytes)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	body, err := encrypt(m.Payload, r, as, salt)
	if err != nil {
		return nil, err
	}
	auth, err := authorization(sub.Endpoint, s.Subject, s.Key, s.now())
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(int(TTL.Seconds())))
	req.Header.Set("Urgency", Urgency)
	if m.Topic != "" {
		req.Header.Set("Topic", m.Topic)
	}
	return req, nil
}
