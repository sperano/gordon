package webpush

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"encoding/binary"
	"errors"
	"fmt"
)

// decrypt is the browser's side of encrypt (RFC 8291 section 3.4, one
// record): what a test reads a sent message with.
func decrypt(msg []byte, ua *ecdh.PrivateKey, auth []byte) ([]byte, error) {
	if len(msg) < headerBytes {
		return nil, errors.New("short message")
	}
	salt, rs, idlen := msg[:saltBytes], binary.BigEndian.Uint32(msg[saltBytes:]), msg[saltBytes+4]
	if rs != recordSize || idlen != pointBytes {
		return nil, fmt.Errorf("record size %d, key id of %d bytes", rs, idlen)
	}
	as, err := ecdh.P256().NewPublicKey(msg[saltBytes+5 : headerBytes])
	if err != nil {
		return nil, err
	}
	// ECDH gives the receiver the sender's shared secret.
	shared, err := ua.ECDH(as)
	if err != nil {
		return nil, err
	}
	cek, nonce, err := deriveFrom(shared, ua.PublicKey(), as, auth, salt)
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
	plain, err := gcm.Open(nil, nonce, msg[headerBytes:], nil)
	if err != nil {
		return nil, err
	}
	if len(plain) == 0 || plain[len(plain)-1] != lastRecordPad {
		return nil, errors.New("no last-record delimiter")
	}
	return plain[:len(plain)-1], nil
}
