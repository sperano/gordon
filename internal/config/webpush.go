package config

import (
	"crypto/ecdsa"

	"github.com/sperano/gordon/internal/webpush"
)

// WebPush is the worker's Web Push sender of the owner's notifications:
// its VAPID private key (GORDON_WEB_PUSH_KEY_FILE, a PEM P-256 key) and
// contact (GORDON_WEB_PUSH_SUBJECT, a mailto: or https: URL). Off (a nil
// Key) while the key file is unset.
type WebPush struct {
	Key     *ecdsa.PrivateKey
	Subject string
}

// On reports whether the worker sends web pushes.
func (w WebPush) On() bool { return w.Key != nil }

// webPush reads the worker's Web Push settings: the subject is required
// with the key, and refused without it.
func (r *reader) webPush() WebPush {
	pemKey := r.secretFile("GORDON_WEB_PUSH_KEY_FILE")
	subject := r.str("GORDON_WEB_PUSH_SUBJECT", "")
	if pemKey == "" {
		if subject != "" {
			r.fail("GORDON_WEB_PUSH_SUBJECT needs GORDON_WEB_PUSH_KEY_FILE")
		}
		return WebPush{}
	}
	key, err := webpush.ParsePrivateKey([]byte(pemKey))
	if err != nil {
		r.fail("GORDON_WEB_PUSH_KEY_FILE: %v", err)
		return WebPush{}
	}
	if !webpush.ValidSubject(subject) {
		r.fail("GORDON_WEB_PUSH_SUBJECT: want a mailto: or https: URL with GORDON_WEB_PUSH_KEY_FILE")
		return WebPush{}
	}
	return WebPush{Key: key, Subject: subject}
}

// webPushKey reads the web mode's VAPID public key
// (GORDON_WEB_PUSH_PUBLIC_KEY_FILE, a PEM P-256 public key) as the web
// app subscribes with it; "" while unset, which hides the bell's push
// toggle. It needs the database, where the subscriptions are stored.
func (r *reader) webPushKey(c Web) string {
	pemKey := r.secretFile("GORDON_WEB_PUSH_PUBLIC_KEY_FILE")
	if pemKey == "" {
		return ""
	}
	if c.DatabaseURL == "" {
		r.fail("GORDON_WEB_PUSH_PUBLIC_KEY_FILE needs GORDON_DATABASE_URL_FILE: the subscriptions are stored there")
		return ""
	}
	key, err := webpush.ParsePublicKey([]byte(pemKey))
	if err != nil {
		r.fail("GORDON_WEB_PUSH_PUBLIC_KEY_FILE: %v", err)
		return ""
	}
	return key
}
