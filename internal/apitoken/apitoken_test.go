package apitoken

import (
	"bytes"
	"crypto/sha256"
	"strings"
	"testing"
)

func TestNewMintsAPrefixedHighEntropyToken(t *testing.T) {
	a, err := New()
	if err != nil {
		t.Fatal(err)
	}
	b, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a.Secret, Prefix) || len(a.Secret) != Length || Length != len(Prefix)+43 {
		t.Fatalf("secret %q (%d characters), want %s and %d characters", a.Secret, len(a.Secret), Prefix, Length)
	}
	if a.Secret == b.Secret || bytes.Equal(a.Hash, b.Hash) {
		t.Fatal("two mints gave the same token")
	}
	want := sha256.Sum256([]byte(a.Secret))
	if !bytes.Equal(a.Hash, want[:]) || !bytes.Equal(Hash(a.Secret), want[:]) {
		t.Fatal("the hash is not the secret's SHA-256")
	}
	if !WellFormed(a.Secret) {
		t.Fatalf("WellFormed(%q) = false", a.Secret)
	}
}

func TestWellFormedRefusesOtherShapes(t *testing.T) {
	good, err := New()
	if err != nil {
		t.Fatal(err)
	}
	body := good.Secret[len(Prefix):]
	for name, s := range map[string]string{
		"empty":             "",
		"no prefix":         body,
		"other prefix":      "ghp_" + body,
		"short":             good.Secret[:Length-1],
		"long":              good.Secret + "A",
		"padding":           Prefix + body[:len(body)-1] + "=",
		"standard base64":   Prefix + strings.Repeat("+", len(body)),
		"space":             Prefix + body[:len(body)-1] + " ",
		"non-ascii":         Prefix + body[:len(body)-2] + "é",
		"non-canonical end": Prefix + body[:len(body)-1] + "B",
	} {
		// A canonical last character of 32 bytes' encoding has its 4 low
		// bits zero, so "B" (000001) is never one.
		if WellFormed(s) {
			t.Errorf("%s: WellFormed(%q) = true", name, s)
		}
	}
}

func TestEqualComparesWholeDigests(t *testing.T) {
	h := Hash("a")
	if !Equal(h, Hash("a")) {
		t.Fatal("Equal of the same digest = false")
	}
	if Equal(h, Hash("b")) || Equal(h[:16], h[:16]) || Equal(nil, nil) {
		t.Fatal("Equal accepted another or a truncated digest")
	}
}

func TestLifetimesAreOrdered(t *testing.T) {
	if !(MinLifetime < DefaultLifetime && DefaultLifetime <= MaxLifetime) {
		t.Fatalf("lifetimes min %v, default %v, max %v out of order", MinLifetime, DefaultLifetime, MaxLifetime)
	}
}
