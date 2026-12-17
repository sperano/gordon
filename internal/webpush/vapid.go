package webpush

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"time"
)

// TokenLifetime is how long a VAPID token is valid; RFC 8292 allows at
// most a day.
const TokenLifetime = 12 * time.Hour

// coordinateBytes is the size of a P-256 signature's r and s.
const coordinateBytes = 32

// ErrKey is a VAPID key that does not parse or is not on P-256.
var ErrKey = errors.New("VAPID key")

// ParsePrivateKey reads a PEM P-256 private key, SEC 1 ("EC PRIVATE
// KEY") or PKCS #8 ("PRIVATE KEY"): OpenTofu's tls_private_key writes
// either.
func ParsePrivateKey(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, fmt.Errorf("%w: no PEM block", ErrKey)
	}
	var key any
	var err error
	switch block.Type {
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(block.Bytes)
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(block.Bytes)
	default:
		return nil, fmt.Errorf("%w: PEM block %q, want EC PRIVATE KEY or PRIVATE KEY", ErrKey, block.Type)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrKey, err)
	}
	ec, ok := key.(*ecdsa.PrivateKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, fmt.Errorf("%w: not a P-256 key", ErrKey)
	}
	return ec, nil
}

// ParsePublicKey reads a PEM P-256 public key ("PUBLIC KEY") and returns
// it as the web app's applicationServerKey: the uncompressed point,
// base64url without padding.
func ParsePublicKey(pemBytes []byte) (string, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil || block.Type != "PUBLIC KEY" {
		return "", fmt.Errorf("%w: no PUBLIC KEY PEM block", ErrKey)
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrKey, err)
	}
	ec, ok := key.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		return "", fmt.Errorf("%w: not a P-256 key", ErrKey)
	}
	return ApplicationServerKey(ec)
}

// ApplicationServerKey is pub as the web app subscribes with it: the
// uncompressed point, base64url without padding.
func ApplicationServerKey(pub *ecdsa.PublicKey) (string, error) {
	b, err := pub.Bytes()
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrKey, err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ValidSubject reports whether subject is a contact RFC 8292 accepts: a
// mailto: or an https: URL.
func ValidSubject(subject string) bool {
	u, err := url.Parse(subject)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "mailto":
		return u.Opaque != ""
	case "https":
		return u.Host != ""
	}
	return false
}

// authorization is RFC 8292's Authorization header for a request to
// endpoint at now: a JWT for the endpoint's origin, signed with key, and
// key's public half.
func authorization(endpoint, subject string, key *ecdsa.PrivateKey, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	header := segment(map[string]string{"typ": "JWT", "alg": "ES256"})
	claims := segment(map[string]any{"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(TokenLifetime).Unix(), "sub": subject})
	signed := header + "." + claims
	digest := sha256.Sum256([]byte(signed))
	sig, err := key.Sign(rand.Reader, digest[:], crypto.SHA256)
	if err != nil {
		return "", err
	}
	raw, err := rawSignature(sig)
	if err != nil {
		return "", err
	}
	public, err := ApplicationServerKey(&key.PublicKey)
	if err != nil {
		return "", err
	}
	return "vapid t=" + signed + "." + base64.RawURLEncoding.EncodeToString(raw) + ", k=" + public, nil
}

// segment is v's JSON, base64url without padding.
func segment(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // maps of strings and numbers always marshal
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// rawSignature turns an ASN.1 ECDSA signature into JWS's r || s.
func rawSignature(der []byte) ([]byte, error) {
	r, s, err := parseASN1Signature(der)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 2*coordinateBytes)
	r.FillBytes(out[:coordinateBytes])
	s.FillBytes(out[coordinateBytes:])
	return out, nil
}

// parseASN1Signature reads an ASN.1 ECDSA signature's r and s.
func parseASN1Signature(der []byte) (r, s *big.Int, err error) {
	var sig struct{ R, S *big.Int }
	rest, err := asn1.Unmarshal(der, &sig)
	if err != nil || len(rest) > 0 || sig.R == nil || sig.S == nil {
		return nil, nil, errors.New("web push: malformed signature")
	}
	return sig.R, sig.S, nil
}
