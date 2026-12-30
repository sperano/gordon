// Package mcp is Gordon's MCP server for agents: Streamable HTTP
// (JSON answers, no server-sent stream) with read tools over a task, its
// transcript, its relations and subtasks and its attachments. An agent
// authenticates with a token minted for its task (Keyring): it reads that
// task and the tasks directly related to it, nothing else. An agent
// without a task of its own (the cluster triage) authenticates with an
// identity token instead, which reaches its identity's tools only; the
// owner's workstation agents' identity tokens name a task in every call.
// A project's ask Session reads a task with the token of the ask it
// answers (MintAskFor, MintTurn), accepted only while that ask is under
// way: the task token's reads, of any task, and its writes that create
// and update tasks.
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

	"github.com/sperano/gordon/internal/event"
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
// key can produce the same MAC. Version 2 since a task's id is its Gordon
// id: a version 1 token named a task by its former key, which may be
// another task's Gordon id, so no token minted before is accepted (the
// ask contexts below likewise).
const macContext = "gordon-mcp/v2/task/"

// identityMACContext is what an identity token's MAC signs before the
// identity's name: distinct from macContext, so no task token is an
// identity's and no identity token a task's.
const identityMACContext = "gordon-mcp/v1/identity/"

// askMACContext is what an ask token's MAC signs before the task id:
// distinct from macContext, so no task token is an ask token and no ask
// token a task token.
const askMACContext = "gordon-mcp/v2/ask/"

// askAgentMACContext is what the MAC of an ask token naming its agent
// (MintAskAs) signs before the task id, a slash and the agent: distinct
// from askMACContext, so a token without its agent never passes for one
// with it.
const askAgentMACContext = "gordon-mcp/v2/ask-agent/"

// planMACContext is what the MAC of a planning token (MintPlan) signs
// before the task id, a slash, the agent, a slash and the request:
// distinct from askAgentMACContext, so no ask token passes for a
// planning token, nor the reverse.
const planMACContext = "gordon-mcp/v2/plan/"

// planSep separates a planning token's agent from its request in the
// token's middle part: no agent name holds it.
const planSep = "/"

// askRequestMACContext is what the MAC of an ask token tied to its ask
// (MintAskFor) signs before the task id, a slash, the agent ("" for
// none), a slash and the ask's request key: distinct from the other ask
// contexts, so no token of another kind passes for one tied to its ask,
// nor the reverse.
const askRequestMACContext = "gordon-mcp/v2/ask-request/"

// askRequestSep separates an ask-tied token's agent from its request key
// in the token's middle part: neither an agent name nor a command key
// holds it, nor planSep, so the two kinds never read as each other.
const askRequestSep = "|"

// AskTokenPrefix starts an ask token's task part:
// gmcp1_ask-<task id>_<MAC>. No identity starts with it.
const AskTokenPrefix = "ask-"

// macLength is a MAC's length in a token: an HMAC-SHA256 in base64url.
var macLength = base64.RawURLEncoding.EncodedLen(sha256.Size)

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

// Principal is who a token authenticates: the agent of task Task
// (> 0), or the identity Identity (one of Identities, Task 0). Ask is set
// for an ask token: Task's reads and task writes, for the ask Session
// answering on it. Agent is the agent an ask token names (MintAskAs),
// the ask Session's: only such a token sends the owner's commands
// (event.AskOwnerCommands); "" for any other token. Plan is the planning
// request a planning token (MintPlan) was minted for, Ask and Agent set
// too: such a token reads, moves a misfiled task (move_task) and
// proposes the task's plan, nothing else (planToolNames); "" for any
// other token. Request is the request key of the ask an ask token tied
// to its ask (MintAskFor) was minted for, Ask set too and Agent the
// ask's agent ("" when its Session's variant is no agent name): the token
// is accepted only while that ask is delivered and unanswered
// (AskStates.AskTokenLive, ask_live.go); "" for any other token.
type Principal struct {
	Task     int64
	Identity string
	Ask      bool
	Agent    string
	Plan     string
	Request  string
}

// ErrShortKey refuses a key shorter than MinKeyBytes.
var ErrShortKey = fmt.Errorf("mcp signing key: want at least %d bytes", MinKeyBytes)

// Keyring mints and verifies task tokens, gmcp1_<task id>_<MAC> (the
// task's Gordon id), the MAC an HMAC-SHA256 of the task id under the
// key, and identity tokens,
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

// Mint returns the token of task task (> 0).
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

// MintAsk returns the ask token of task task (> 0):
// gmcp1_ask-<task>_<MAC>, deterministic like a task token. The ask lane
// no longer mints it (MintTurn), and Gordon still accepts it until a
// later step refuses it; it reads what the task's token reads and
// creates and updates tasks (askToolNames).
func (k *Keyring) MintAsk(task int64) string {
	id := strconv.FormatInt(task, 10)
	return tokenPrefix + tokenSep + AskTokenPrefix + id + tokenSep + base64.RawURLEncoding.EncodeToString(k.askMAC(id))
}

// MintAskAs returns the ask token of task task (> 0) for the ask
// Session of agent (an agent name, event.ValidAgent):
// gmcp1_ask-<task>_<agent in base64url>_<MAC>, the MAC over the task and
// the agent. It does what MintAsk's does and sends the owner's commands
// for the asked task, recorded as agent's. The agent's base64url keeps
// the token within the ask hook's characters (A-Z a-z 0-9 _ -); the MAC's
// fixed length tells it apart from the agent.
func (k *Keyring) MintAskAs(task int64, agent string) (string, error) {
	if !event.ValidAgent(agent) {
		return "", fmt.Errorf("ask token: agent %q is no agent name", agent)
	}
	id := strconv.FormatInt(task, 10)
	return tokenPrefix + tokenSep + AskTokenPrefix + id + tokenSep + base64.RawURLEncoding.EncodeToString([]byte(agent)) +
		tokenSep + base64.RawURLEncoding.EncodeToString(k.askAgentMAC(id, agent)), nil
}

// MintPlan returns the planning token of task task's planning request
// request (a plan-now's key, event.ValidCommandKey) for the ask Session
// of agent (event.ValidAgent): gmcp1_ask-<task>_<agent/request in
// base64url>_<MAC>, the MAC over the task, the agent and the request
// under planMACContext. It has an ask token's shape, which the Session's
// hook reads as one, but reads, moves a misfiled task (move_task) and
// proposes the task's plan only, and only while that request is pending.
func (k *Keyring) MintPlan(task int64, agent, request string) (string, error) {
	switch {
	case !event.ValidAgent(agent):
		return "", fmt.Errorf("planning token: agent %q is no agent name", agent)
	case !event.ValidCommandKey(request, event.MaxCommandKeyLength):
		return "", fmt.Errorf("planning token: request %q is no command key", request)
	}
	id := strconv.FormatInt(task, 10)
	return tokenPrefix + tokenSep + AskTokenPrefix + id + tokenSep +
		base64.RawURLEncoding.EncodeToString([]byte(agent+planSep+request)) + tokenSep +
		base64.RawURLEncoding.EncodeToString(k.planMAC(id, agent, request)), nil
}

// Verify returns the task a task token was minted for; an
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
	if id, ok := strings.CutPrefix(parts[1], AskTokenPrefix); ok && len(parts[2]) > macLength {
		return k.authenticateAskAs(id, parts[2])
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

// authenticateAskAs returns the principal of an ask token naming its
// agent (MintAskAs), rest <agent in base64url>_<MAC>, of a planning
// token (MintPlan), rest <agent/request in base64url>_<MAC>, or of an ask
// token tied to its ask (MintAskFor), rest <agent|request in
// base64url>_<MAC>.
func (k *Keyring) authenticateAskAs(id, rest string) (Principal, error) {
	cut := len(rest) - macLength - len(tokenSep)
	if cut <= 0 || rest[cut:cut+len(tokenSep)] != tokenSep {
		return Principal{}, errBadToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(rest[:cut])
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != rest[:cut] {
		return Principal{}, errBadToken
	}
	mac, err := base64.RawURLEncoding.DecodeString(rest[cut+len(tokenSep):])
	task, perr := strconv.ParseInt(id, 10, 64)
	if err != nil || perr != nil || task <= 0 || strconv.FormatInt(task, 10) != id {
		return Principal{}, errBadToken
	}
	if agent, request, ok := strings.Cut(string(raw), askRequestSep); ok {
		return k.authenticateAskFor(task, id, agent, request, mac)
	}
	agent, request, plan := strings.Cut(string(raw), planSep)
	switch {
	case !event.ValidAgent(agent):
		return Principal{}, errBadToken
	case !plan && hmac.Equal(mac, k.askAgentMAC(id, agent)):
		return Principal{Task: task, Ask: true, Agent: agent}, nil
	case plan && event.ValidCommandKey(request, event.MaxCommandKeyLength) &&
		hmac.Equal(mac, k.planMAC(id, agent, request)):
		return Principal{Task: task, Ask: true, Agent: agent, Plan: request}, nil
	}
	return Principal{}, errBadToken
}

var errBadToken = errors.New("invalid token")

func (k *Keyring) mac(id string) []byte { return k.sign(macContext + id) }

func (k *Keyring) identityMAC(name string) []byte { return k.sign(identityMACContext + name) }

func (k *Keyring) askMAC(id string) []byte { return k.sign(askMACContext + id) }

func (k *Keyring) askAgentMAC(id, agent string) []byte {
	return k.sign(askAgentMACContext + id + "/" + agent)
}

func (k *Keyring) planMAC(id, agent, request string) []byte {
	return k.sign(planMACContext + id + planSep + agent + planSep + request)
}

func (k *Keyring) sign(msg string) []byte {
	h := hmac.New(sha256.New, k.key)
	h.Write([]byte(msg))
	return h.Sum(nil)
}
