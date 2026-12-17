// Package webpush sends the owner's notifications to the browsers that
// subscribed to them (the web app's service worker): the message is
// encrypted for the subscription (RFC 8291, aes128gcm) and the request
// signed with Gordon's VAPID key (RFC 8292).
package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// Sizes of RFC 8291's message: the salt, the receiver's authentication
// secret, an uncompressed P-256 point, and the content encryption key
// and nonce it derives.
const (
	saltBytes     = 16
	authBytes     = 16
	pointBytes    = 65
	cekBytes      = 16
	nonceBytes    = 12
	gcmTagBytes   = 16
	recordSize    = 4096
	headerBytes   = saltBytes + 4 + 1 + pointBytes
	lastRecordPad = 0x02
)

// MaxPayload is the largest plaintext one message carries: push services
// accept a body of at most recordSize bytes, which holds the header, the
// GCM tag and the last-record delimiter besides the plaintext.
const MaxPayload = recordSize - headerBytes - gcmTagBytes - 1

// RFC 8291's HKDF info strings.
const (
	keyInfo   = "WebPush: info\x00"
	cekInfo   = "Content-Encoding: aes128gcm\x00"
	nonceInfo = "Content-Encoding: nonce\x00"
)

// ErrPayloadTooLarge is a plaintext past MaxPayload.
var ErrPayloadTooLarge = errors.New("web push: payload too large")

// receiver is a subscription's keys: its public key and authentication
// secret.
type receiver struct {
	public *ecdh.PublicKey
	auth   []byte
}

// encrypt is RFC 8291's message of plaintext for r, from the sender's
// one-time key as and salt: the aes128gcm header (salt, record size, the
// sender's public key) and one record.
func encrypt(plaintext []byte, r receiver, as *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(plaintext) > MaxPayload {
		return nil, ErrPayloadTooLarge
	}
	if len(salt) != saltBytes || len(r.auth) != authBytes {
		return nil, fmt.Errorf("web push: salt of %d bytes, secret of %d", len(salt), len(r.auth))
	}
	cek, nonce, err := derive(r, as, salt)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, headerBytes+len(plaintext)+1+gcmTagBytes)
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, pointBytes)
	out = append(out, as.PublicKey().Bytes()...)
	record := append(append(make([]byte, 0, len(plaintext)+1), plaintext...), lastRecordPad)
	return gcm.Seal(out, nonce, record, nil), nil
}

// derive is RFC 8291 section 3.4's content encryption key and nonce.
func derive(r receiver, as *ecdh.PrivateKey, salt []byte) (cek, nonce []byte, err error) {
	shared, err := as.ECDH(r.public)
	if err != nil {
		return nil, nil, err
	}
	return deriveFrom(shared, r.public, as.PublicKey(), r.auth, salt)
}

// deriveFrom is derive from the ECDH shared secret, the receiver's and
// the sender's public keys, the receiver's secret and the salt.
func deriveFrom(shared []byte, ua, as *ecdh.PublicKey, auth, salt []byte) (cek, nonce []byte, err error) {
	prkKey, err := hkdf.Extract(sha256.New, shared, auth)
	if err != nil {
		return nil, nil, err
	}
	info := keyInfo + string(ua.Bytes()) + string(as.Bytes())
	ikm, err := hkdf.Expand(sha256.New, prkKey, info, sha256.Size)
	if err != nil {
		return nil, nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, nil, err
	}
	if cek, err = hkdf.Expand(sha256.New, prk, cekInfo, cekBytes); err != nil {
		return nil, nil, err
	}
	nonce, err = hkdf.Expand(sha256.New, prk, nonceInfo, nonceBytes)
	return cek, nonce, err
}
