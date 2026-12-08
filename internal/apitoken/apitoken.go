// Package apitoken is the format of the API tokens native clients
// authenticate with on the web mode's token listener: minted by the owner
// in the web app, shown once, stored only as their SHA-256 digest.
//
// A token is Prefix followed by SecretBytes random bytes in unpadded
// base64url. The prefix makes a leaked token greppable (and scrubbed from
// logs by internal/logging). The digest needs no slow, salted hash: a
// password hash protects low-entropy secrets a person chose against
// guessing from a stolen table, but a token carries 256 random bits, so
// guessing a preimage of its digest is as infeasible as guessing the token
// itself; a fast digest also keeps the per-request lookup cheap.
package apitoken

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
)

// Prefix starts every token.
const Prefix = "gordon_pat_"

// SecretBytes is the random part's size: 256 bits.
const SecretBytes = 32

// HashBytes is the stored digest's size (SHA-256).
const HashBytes = sha256.Size

// Length is a token's length in characters.
var Length = len(Prefix) + base64.RawURLEncoding.EncodedLen(SecretBytes)

// Lifetimes of a token: DefaultLifetime when the owner names none, at
// most MaxLifetime, at least MinLifetime. A token never lives forever.
const (
	Day             = 24 * time.Hour
	DefaultLifetime = 90 * Day
	MaxLifetime     = 365 * Day
	MinLifetime     = Day
)

// MaxNameBytes bounds a token's name (its device or client label).
const MaxNameBytes = 100

// Token is a freshly minted token: Secret is shown to the owner once and
// never stored; Hash is what is.
type Token struct {
	Secret string
	Hash   []byte
}

// New mints a token from the system's random source.
func New() (Token, error) {
	b := make([]byte, SecretBytes)
	if _, err := rand.Read(b); err != nil {
		return Token{}, fmt.Errorf("minting an API token: %w", err)
	}
	secret := Prefix + base64.RawURLEncoding.EncodeToString(b)
	return Token{Secret: secret, Hash: Hash(secret)}, nil
}

// Hash is the stored digest of secret.
func Hash(secret string) []byte {
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

// WellFormed reports whether s has a token's shape: the prefix, the
// length and base64url characters only. A malformed value is refused
// without a database lookup.
func WellFormed(s string) bool {
	if len(s) != Length || !strings.HasPrefix(s, Prefix) {
		return false
	}
	_, err := base64.RawURLEncoding.Strict().DecodeString(s[len(Prefix):])
	return err == nil
}

// Equal compares two digests in constant time.
func Equal(a, b []byte) bool {
	return len(a) == HashBytes && subtle.ConstantTimeCompare(a, b) == 1
}
