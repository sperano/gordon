// Package mcp is Gordon's MCP server for agents: Streamable HTTP
// (JSON answers, no server-sent stream) with read tools over a task, its
// transcript, its relations and subtasks and its attachments. An agent
// authenticates with a token minted for its task (Keyring): it reads that
// task and the tasks directly related to it, nothing else.
package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// MinKeyBytes is the shortest signing key a Keyring takes.
const MinKeyBytes = 32

// tokenPrefix starts every token: it names the scheme and its version,
// so a later scheme can tell its tokens apart.
const tokenPrefix = "gmcp1"

// tokenSep separates a token's prefix, task and MAC. The MAC's base64url
// may hold it too, so a token splits into at most three parts.
const tokenSep = "_"

// macContext is what a MAC signs before the task id: no other use of the
// key can produce the same MAC.
const macContext = "gordon-mcp/v1/task/"

// ErrShortKey refuses a key shorter than MinKeyBytes.
var ErrShortKey = fmt.Errorf("mcp signing key: want at least %d bytes", MinKeyBytes)

// Keyring mints and verifies task tokens: gmcp1_<Vikunja task id>_<MAC>,
// the MAC an HMAC-SHA256 of the task id under the key. A token is
// deterministic (the same task always gets the same token, so a rebuilt
// Task renders the same spec) and grants its task only; rotating the key
// revokes every token.
type Keyring struct{ key []byte }

// NewKeyring returns the keyring of key.
func NewKeyring(key []byte) (*Keyring, error) {
	if len(key) < MinKeyBytes {
		return nil, ErrShortKey
	}
	return &Keyring{key: append([]byte(nil), key...)}, nil
}

// Mint returns the token of Vikunja task task (> 0).
func (k *Keyring) Mint(task int64) string {
	id := strconv.FormatInt(task, 10)
	return tokenPrefix + tokenSep + id + tokenSep + base64.RawURLEncoding.EncodeToString(k.mac(id))
}

// Verify returns the Vikunja task a token was minted for.
func (k *Keyring) Verify(token string) (int64, error) {
	parts := strings.SplitN(token, tokenSep, 3)
	if len(parts) != 3 || parts[0] != tokenPrefix {
		return 0, errBadToken
	}
	task, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || task <= 0 || strconv.FormatInt(task, 10) != parts[1] {
		return 0, errBadToken
	}
	mac, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(mac, k.mac(parts[1])) {
		return 0, errBadToken
	}
	return task, nil
}

var errBadToken = errors.New("invalid token")

func (k *Keyring) mac(id string) []byte {
	h := hmac.New(sha256.New, k.key)
	h.Write([]byte(macContext + id))
	return h.Sum(nil)
}
