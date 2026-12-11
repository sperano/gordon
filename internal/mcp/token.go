// Package mcp is Gordon's MCP server for agents: Streamable HTTP
// (JSON answers, no server-sent stream) with read tools over a task, its
// transcript, its relations and subtasks and its attachments. An agent
// authenticates with a token minted for its task (Keyring): it reads that
// task and the tasks directly related to it, nothing else. An agent
// without a task of its own (the cluster triage) authenticates with an
// identity token instead, which reaches its identity's tools only. A
// project's ask Session authenticates with an ask token (MintAsk), which
// reads the tasks of its project and writes nothing.
package mcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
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

// askMACContext is what an ask token's MAC signs before the project's
// name: distinct from the task and identity contexts.
const askMACContext = "gordon-mcp/v1/ask/"

// AskTokenPrefix starts the name part of an ask token, before the
// project: gmcp1_ask-<project>_<MAC>. No identity in Identities starts
// with it.
const AskTokenPrefix = "ask-"

// maxProjectName is the longest project name an ask token takes.
const maxProjectName = 63

// projectName is the shape of a project name an ask token takes: no
// tokenSep, never a number alone (a task token's).
var projectName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)

// ErrBadProject refuses minting an ask token of a malformed project name.
var ErrBadProject = errors.New("invalid MCP ask project")

// IdentityClusterTriage is the cluster triage agent's identity: it files
// tasks and finds the ones filed before, and reads no task's thread.
const IdentityClusterTriage = "cluster-triage"

// Identities are the identities a token may name: never a number (a
// task token's) nor holding tokenSep.
var Identities = []string{IdentityClusterTriage}

// ErrUnknownIdentity refuses minting a token of an identity not in
// Identities.
var ErrUnknownIdentity = errors.New("unknown MCP identity")

// Principal is who a token authenticates: the agent of Vikunja task Task
// (> 0), the identity Identity (one of Identities), or the ask Session
// of project Project; exactly one is set.
type Principal struct {
	Task     int64
	Identity string
	Project  string
}

// ErrShortKey refuses a key shorter than MinKeyBytes.
var ErrShortKey = fmt.Errorf("mcp signing key: want at least %d bytes", MinKeyBytes)

// Keyring mints and verifies task tokens, gmcp1_<Vikunja task id>_<MAC>,
// the MAC an HMAC-SHA256 of the task id under the key, and identity
// tokens, gmcp1_<identity>_<MAC> (MintIdentity, Authenticate), the MAC
// one under a separate domain so neither kind passes for the other. A
// token is deterministic (the same task or identity always gets the same
// token, so a rebuilt Task renders the same spec) and grants its task or
// identity only; rotating the key revokes every token.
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

// MintAsk returns the ask token of project: gmcp1_ask-<project>_<MAC>,
// deterministic like a task token. It reads the project's tasks only.
func (k *Keyring) MintAsk(project string) (string, error) {
	if !validProject(project) {
		return "", fmt.Errorf("%w %q: want at most %d of A-Z a-z 0-9 . -, starting with a letter or digit",
			ErrBadProject, project, maxProjectName)
	}
	return tokenPrefix + tokenSep + AskTokenPrefix + project + tokenSep +
		base64.RawURLEncoding.EncodeToString(k.askMAC(project)), nil
}

// validProject reports whether name is a project an ask token may name.
func validProject(name string) bool {
	return len(name) <= maxProjectName && projectName.MatchString(name)
}

// Verify returns the Vikunja task a task token was minted for; an
// identity token is refused.
func (k *Keyring) Verify(token string) (int64, error) {
	p, err := k.Authenticate(token)
	if err != nil || p.Task == 0 {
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
	if project, ok := strings.CutPrefix(parts[1], AskTokenPrefix); ok {
		if !validProject(project) || !hmac.Equal(mac, k.askMAC(project)) {
			return Principal{}, errBadToken
		}
		return Principal{Project: project}, nil
	}
	task, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || task <= 0 || strconv.FormatInt(task, 10) != parts[1] || !hmac.Equal(mac, k.mac(parts[1])) {
		return Principal{}, errBadToken
	}
	return Principal{Task: task}, nil
}

var errBadToken = errors.New("invalid token")

func (k *Keyring) mac(id string) []byte { return k.sign(macContext + id) }

func (k *Keyring) identityMAC(name string) []byte { return k.sign(identityMACContext + name) }

func (k *Keyring) askMAC(project string) []byte { return k.sign(askMACContext + project) }

func (k *Keyring) sign(msg string) []byte {
	h := hmac.New(sha256.New, k.key)
	h.Write([]byte(msg))
	return h.Sum(nil)
}
