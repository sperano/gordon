package webpush

import (
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
)

// MaxEndpoint is the longest endpoint a subscription may have; push
// services' are a few hundred bytes.
const MaxEndpoint = 2048

// Subscription is a browser's push subscription (PushSubscription's
// toJSON): the push service's endpoint, the browser's P-256 public key
// and its authentication secret, both base64url.
type Subscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// ErrSubscription is a subscription Validate refuses.
var ErrSubscription = errors.New("invalid push subscription")

// Validate refuses a subscription Gordon could not send to, or should
// not: an endpoint that is not an HTTPS URL on a host name (an IP
// literal is no push service's), or keys that do not decode. A name that
// resolves to the cluster's or the host's addresses passes: NewClient's
// dialer refuses it.
func (s Subscription) Validate() error {
	if err := validEndpoint(s.Endpoint); err != nil {
		return err
	}
	_, err := s.receiver()
	return err
}

func validEndpoint(endpoint string) error {
	if len(endpoint) > MaxEndpoint {
		return fmt.Errorf("%w: endpoint longer than %d bytes", ErrSubscription, MaxEndpoint)
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("%w: the endpoint must be an https URL", ErrSubscription)
	}
	if net.ParseIP(u.Hostname()) != nil {
		return fmt.Errorf("%w: the endpoint's host must be a name, not an address", ErrSubscription)
	}
	return nil
}

// receiver decodes the subscription's keys.
func (s Subscription) receiver() (receiver, error) {
	point, err := decode(s.P256dh)
	if err != nil || len(point) != pointBytes {
		return receiver{}, fmt.Errorf("%w: p256dh is not a base64url P-256 point", ErrSubscription)
	}
	public, err := ecdh.P256().NewPublicKey(point)
	if err != nil {
		return receiver{}, fmt.Errorf("%w: p256dh is not on P-256", ErrSubscription)
	}
	auth, err := decode(s.Auth)
	if err != nil || len(auth) != authBytes {
		return receiver{}, fmt.Errorf("%w: auth is not a base64url %d-byte secret", ErrSubscription, authBytes)
	}
	return receiver{public: public, auth: auth}, nil
}

// decode reads base64url with or without padding, as browsers send
// either.
func decode(s string) ([]byte, error) {
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(s)
}
