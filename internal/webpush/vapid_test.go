package webpush

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"
)

// newKey is a fresh P-256 key.
func newKey(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func pemOf(typ string, der []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der})
}

func sec1(t *testing.T, k *ecdsa.PrivateKey) []byte {
	t.Helper()
	der, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return pemOf("EC PRIVATE KEY", der)
}

func pkcs8(t *testing.T, k any) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return pemOf("PRIVATE KEY", der)
}

func pkix(t *testing.T, k any) []byte {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return pemOf("PUBLIC KEY", der)
}

func TestParsePrivateKeyReadsSEC1AndPKCS8(t *testing.T) {
	k := newKey(t)
	for name, in := range map[string][]byte{"sec1": sec1(t, k), "pkcs8": pkcs8(t, k)} {
		got, err := ParsePrivateKey(in)
		if err != nil || !got.Equal(k) {
			t.Errorf("%s: ParsePrivateKey = %v, %v; want the key", name, got, err)
		}
	}
}

func TestParsePrivateKeyRefuses(t *testing.T) {
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		in   []byte
		want string
	}{
		"no PEM":     {[]byte("nope"), "VAPID key: no PEM block"},
		"wrong type": {pemOf("CERTIFICATE", []byte{1}), `VAPID key: PEM block "CERTIFICATE", want EC PRIVATE KEY or PRIVATE KEY`},
		"P-384":      {pkcs8(t, p384), "VAPID key: not a P-256 key"},
	} {
		_, err := ParsePrivateKey(tc.in)
		if !errors.Is(err, ErrKey) || err.Error() != tc.want {
			t.Errorf("%s: ParsePrivateKey = %v, want %q", name, err, tc.want)
		}
	}
	if _, err := ParsePrivateKey(pemOf("EC PRIVATE KEY", []byte{1, 2})); !errors.Is(err, ErrKey) {
		t.Errorf("garbage DER: ParsePrivateKey = %v, want ErrKey", err)
	}
}

func TestParsePublicKeyIsTheUncompressedPoint(t *testing.T) {
	k := newKey(t)
	got, err := ParsePublicKey(pkix(t, &k.PublicKey))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(got)
	if err != nil || len(raw) != pointBytes || raw[0] != 4 {
		t.Fatalf("ParsePublicKey = %q (%d bytes, %v), want a base64url uncompressed point", got, len(raw), err)
	}
	x, y := new(big.Int).SetBytes(raw[1:33]), new(big.Int).SetBytes(raw[33:])
	if x.Cmp(k.X) != 0 || y.Cmp(k.Y) != 0 {
		t.Fatal("ParsePublicKey's point is not the key's")
	}
}

func TestParsePublicKeyRefuses(t *testing.T) {
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		in   []byte
		want string
	}{
		"no PEM":      {[]byte("nope"), "VAPID key: no PUBLIC KEY PEM block"},
		"private PEM": {sec1(t, newKey(t)), "VAPID key: no PUBLIC KEY PEM block"},
		"P-384":       {pkix(t, &p384.PublicKey), "VAPID key: not a P-256 key"},
	} {
		_, err := ParsePublicKey(tc.in)
		if !errors.Is(err, ErrKey) || err.Error() != tc.want {
			t.Errorf("%s: ParsePublicKey = %v, want %q", name, err, tc.want)
		}
	}
}

func TestValidSubject(t *testing.T) {
	for in, want := range map[string]bool{
		"mailto:owner@example.com": true,
		"https://gordon.example":   true,
		"mailto:":                  false,
		"https://":                 false,
		"http://gordon.example":    false,
		"owner@example.com":        false,
		"":                         false,
	} {
		if got := ValidSubject(in); got != want {
			t.Errorf("ValidSubject(%q) = %v, want %v", in, got, want)
		}
	}
}

// TestAuthorizationIsASignedVAPIDToken: the token's header and claims
// (the endpoint's origin, the expiry, the subject), its ES256 signature
// by the key, and the key's public half.
func TestAuthorizationIsASignedVAPIDToken(t *testing.T) {
	k := newKey(t)
	now := time.Date(2026, 12, 17, 3, 0, 0, 0, time.UTC)
	got, err := authorization("https://push.example.net:8443/send/abc?x=1", "mailto:o@example.com", k, now)
	if err != nil {
		t.Fatal(err)
	}
	rest, ok := strings.CutPrefix(got, "vapid t=")
	token, public, ok2 := strings.Cut(rest, ", k=")
	if !ok || !ok2 {
		t.Fatalf("authorization = %q, want vapid t=<token>, k=<key>", got)
	}
	wantKey, err := ApplicationServerKey(&k.PublicKey)
	if err != nil || public != wantKey {
		t.Fatalf("k = %q, want %q", public, wantKey)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token %q has %d parts", token, len(parts))
	}
	var header map[string]string
	var claims map[string]any
	if err := json.Unmarshal(b64(t, parts[0]), &header); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b64(t, parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	if header["typ"] != "JWT" || header["alg"] != "ES256" || len(header) != 2 {
		t.Errorf("header = %v", header)
	}
	wantExp := float64(now.Add(TokenLifetime).Unix())
	if claims["aud"] != "https://push.example.net:8443" || claims["exp"] != wantExp ||
		claims["sub"] != "mailto:o@example.com" || len(claims) != 3 {
		t.Errorf("claims = %v, want aud https://push.example.net:8443, exp %v, sub", claims, wantExp)
	}
	sig := b64(t, parts[2])
	if len(sig) != 2*coordinateBytes {
		t.Fatalf("signature of %d bytes, want %d", len(sig), 2*coordinateBytes)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r, s := new(big.Int).SetBytes(sig[:coordinateBytes]), new(big.Int).SetBytes(sig[coordinateBytes:])
	if !ecdsa.Verify(&k.PublicKey, digest[:], r, s) {
		t.Fatal("the token's signature does not verify")
	}
}

func TestParseASN1SignatureRefusesGarbage(t *testing.T) {
	if _, _, err := parseASN1Signature([]byte{1, 2, 3}); err == nil || err.Error() != "web push: malformed signature" {
		t.Fatalf("parseASN1Signature = %v", err)
	}
}
