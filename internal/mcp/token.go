// Package mcp is Gordon's MCP server for agents: Streamable HTTP
// (JSON answers, no server-sent stream) with read tools over a task, its
// transcript, its relations and subtasks and its attachments. An agent
// authenticates with a token minted for its task (Keyring): it reads that
// task and the tasks directly related to it, nothing else. An agent
// without a task of its own (the cluster triage) authenticates with an
// identity token instead, which reaches its identity's tools only; the
// owner's workstation agents' identity tokens name a task in every call.
// A project's ask Session reads a task with the ask token minted for
// that ask (MintAsk): the task token's reads, and its writes that
// create and update tasks.
package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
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

// identityMACContext is what an identity token's MAC signs before the
// identity's name: distinct from macContext, so no task token is an
// identity's and no identity token a task's.
const identityMACContext = "gordon-mcp/v1/identity/"

// askMACContext is what an ask token's MAC signs before the task id:
// distinct from macContext, so no task token is an ask token and no ask
// token a task token.
const askMACContext = "gordon-mcp/v1/ask/"

// AskTokenPrefix starts an ask token's task part:
// gmcp1_ask-<Vikunja task id>_<MAC>. No identity starts with it.
const AskTokenPrefix = "ask-"

// IdentityClusterTriage is the cluster triage agent's identity: it files
// tasks and finds the ones filed before, and reads no task's thread.
const IdentityClusterTriage = "cluster-triage"

// IdentityGlobalChat is the owner's always-on global chat Session. It
// searches tasks across every configured project and gets a workstation
// agent's tools on the task each call names.
const IdentityGlobalChat = "global-chat"

// IdentityWorkstationPrefix starts a workstation agent's identity,
// workstation-<agent>: one of the owner's own agents (WorkstationAgents),
// which names the task of every tool call (workstation.go).
const IdentityWorkstationPrefix = "workstation-"

// WorkstationAgents are the owner's workstation agents that get an
// identity.
var WorkstationAgents = []string{"claude", "codex", "opencode"}

// Identities are the identities a token may name: never a number (a
// task token's), nor starting with AskTokenPrefix, nor holding tokenSep.
var Identities = append([]string{IdentityClusterTriage, IdentityGlobalChat}, workstationIdentities()...)

// workstationIdentities are the identities of WorkstationAgents.
func workstationIdentities() []string {
	out := make([]string, 0, len(WorkstationAgents))
	for _, a := range WorkstationAgents {
		out = append(out, IdentityWorkstationPrefix+a)
	}
	return out
}

// IsWorkstation reports whether identity is a workstation agent's.
func IsWorkstation(identity string) bool {
	return strings.HasPrefix(identity, IdentityWorkstationPrefix) && slices.Contains(Identities, identity)
}

// ErrUnknownIdentity refuses minting a token of an identity not in
// Identities.
var ErrUnknownIdentity = errors.New("unknown MCP identity")

// Principal is who a token authenticates: the agent of Vikunja task Task
// (> 0), or the identity Identity (one of Identities, Task 0). Ask is set
// for an ask token: Task's reads and task writes, for the ask Session
// answering on it.
type Principal struct {
	Task     int64
	Identity string
	Ask      bool
}

// ErrShortKey refuses a key shorter than MinKeyBytes.
var ErrShortKey = fmt.Errorf("mcp signing key: want at least %d bytes", MinKeyBytes)

// Keyring mints and verifies task tokens, gmcp1_<task key>_<MAC> (the
// Vikunja id, or the Gordon id of a Gordon-only task), the MAC an
// HMAC-SHA256 of the task key under the key, and identity tokens,
// gmcp1_<identity>_<MAC> (MintIdentity, Authenticate), and ask tokens,
// gmcp1_ask-<task>_<MAC> (MintAsk, Authenticate), each MAC under its own
// domain so no kind passes for another. A token is deterministic (the
// same task or identity always gets the same token, so a rebuilt Task
// renders the same spec) and grants its task or identity only (an ask
// token, its task's reads); rotating the key revokes every token.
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

// MintIdentity returns the token of identity name (one of Identities):
// gmcp1_<name>_<MAC>, deterministic like a task token.
func (k *Keyring) MintIdentity(name string) (string, error) {
	if !slices.Contains(Identities, name) {
		return "", fmt.Errorf("%w %q: want one of %v", ErrUnknownIdentity, name, Identities)
	}
	return tokenPrefix + tokenSep + name + tokenSep + base64.RawURLEncoding.EncodeToString(k.identityMAC(name)), nil
}

// MintAsk returns the ask token of Vikunja task task (> 0):
// gmcp1_ask-<task>_<MAC>, deterministic like a task token. The ask lane
// hands it to the Session with each ask on the task; it reads what the
// task's token reads and creates and updates tasks (askToolNames).
func (k *Keyring) MintAsk(task int64) string {
	id := strconv.FormatInt(task, 10)
	return tokenPrefix + tokenSep + AskTokenPrefix + id + tokenSep + base64.RawURLEncoding.EncodeToString(k.askMAC(id))
}

// Verify returns the Vikunja task a task token was minted for; an
// identity or ask token is refused.
func (k *Keyring) Verify(token string) (int64, error) {
	p, err := k.Authenticate(token)
	if err != nil || p.Task == 0 || p.Ask {
		return 0, errBadToken
	}
	return p.Task, nil
}

// Authenticate returns the principal a task, identity or ask token was
// minted for.
func (k *Keyring) Authenticate(token string) (Principal, error) {
	parts := strings.SplitN(token, tokenSep, 3)
	if len(parts) != 3 || parts[0] != tokenPrefix {
		return Principal{}, errBadToken
	}
	mac, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Principal{}, errBadToken
	}
	if slices.Contains(Identities, parts[1]) {
		if !hmac.Equal(mac, k.identityMAC(parts[1])) {
			return Principal{}, errBadToken
		}
		return Principal{Identity: parts[1]}, nil
	}
	id, ask := strings.CutPrefix(parts[1], AskTokenPrefix)
	sign := k.mac
	if ask {
		sign = k.askMAC
	}
	task, err := strconv.ParseInt(id, 10, 64)
	if err != nil || task <= 0 || strconv.FormatInt(task, 10) != id || !hmac.Equal(mac, sign(id)) {
		return Principal{}, errBadToken
	}
	return Principal{Task: task, Ask: ask}, nil
}

var errBadToken = errors.New("invalid token")

func (k *Keyring) mac(id string) []byte { return k.sign(macContext + id) }

func (k *Keyring) identityMAC(name string) []byte { return k.sign(identityMACContext + name) }

func (k *Keyring) askMAC(id string) []byte { return k.sign(askMACContext + id) }

func (k *Keyring) sign(msg string) []byte {
	h := hmac.New(sha256.New, k.key)
	h.Write([]byte(msg))
	return h.Sum(nil)
}
