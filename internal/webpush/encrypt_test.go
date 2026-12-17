package webpush

import (
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// RFC 8291 section 5's example: the receiver's keys and secret, the
// sender's one-time key and salt, and the message they make.
const (
	rfcAuth       = "BTBZMqHH6r4Tts7J_aSIgg"
	rfcUAPrivate  = "q1dXpw3UpT5VOmu_cf_v6ih07Aems3njxI-JWgLcM94"
	rfcUAPublic   = "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"
	rfcASPrivate  = "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"
	rfcSalt       = "DGv6ra1nlYgDCS1FRnbzlw"
	rfcPlaintext  = "When I grow up, I want to be a watermelon"
	rfcCiphertext = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27ml" +
		"mlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPT" +
		"pK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
)

func b64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func rfcReceiver(t *testing.T) receiver {
	t.Helper()
	r, err := Subscription{Endpoint: "https://push.example.net/x", P256dh: rfcUAPublic, Auth: rfcAuth}.receiver()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestEncryptMatchesRFC8291Example(t *testing.T) {
	as, err := ecdh.P256().NewPrivateKey(b64(t, rfcASPrivate))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encrypt([]byte(rfcPlaintext), rfcReceiver(t), as, b64(t, rfcSalt))
	if err != nil {
		t.Fatal(err)
	}
	if enc := base64.RawURLEncoding.EncodeToString(got); enc != rfcCiphertext {
		t.Fatalf("encrypt = %s\nwant      %s", enc, rfcCiphertext)
	}
}

func TestDecryptOpensTheRFC8291Example(t *testing.T) {
	ua, err := ecdh.P256().NewPrivateKey(b64(t, rfcUAPrivate))
	if err != nil {
		t.Fatal(err)
	}
	got, err := decrypt(b64(t, rfcCiphertext), ua, b64(t, rfcAuth))
	if err != nil || string(got) != rfcPlaintext {
		t.Fatalf("decrypt = %q, %v; want %q", got, err, rfcPlaintext)
	}
}

func TestEncryptRefusesAPayloadPastTheRecord(t *testing.T) {
	as, err := ecdh.P256().NewPrivateKey(b64(t, rfcASPrivate))
	if err != nil {
		t.Fatal(err)
	}
	// RFC 8291 section 4: 4096 bytes of record hold a 3993-byte plaintext
	// (86 of header, 16 of tag, 1 of padding delimiter).
	const rfcMaxPlaintext, rfcMaxRecord = 3993, 4096
	if MaxPayload != rfcMaxPlaintext {
		t.Fatalf("MaxPayload = %d, want %d", MaxPayload, rfcMaxPlaintext)
	}
	out, err := encrypt([]byte(strings.Repeat("x", MaxPayload)), rfcReceiver(t), as, b64(t, rfcSalt))
	if err != nil || len(out) > rfcMaxRecord {
		t.Fatalf("encrypt of MaxPayload bytes = %d bytes, %v; want at most %d, nil", len(out), err, rfcMaxRecord)
	}
	_, err = encrypt([]byte(strings.Repeat("x", MaxPayload+1)), rfcReceiver(t), as, b64(t, rfcSalt))
	if !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("encrypt past MaxPayload = %v, want ErrPayloadTooLarge", err)
	}
}

func TestEncryptRefusesABadSalt(t *testing.T) {
	as, err := ecdh.P256().NewPrivateKey(b64(t, rfcASPrivate))
	if err != nil {
		t.Fatal(err)
	}
	_, err = encrypt([]byte("x"), rfcReceiver(t), as, []byte("short"))
	if err == nil || err.Error() != "web push: salt of 5 bytes, secret of 16" {
		t.Fatalf("encrypt with a short salt = %v", err)
	}
}
