package mcp

import (
	"crypto/hmac"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// An ask's turn carries a token tied to that ask (MintAskFor): the ask
// lane puts it in the message, and the project's ask Session pulls it
// from the session store's ask-token route with its own credential
// (MintSession). Gordon accepts it only while its ask is delivered and
// unanswered (AskStates, ask_live.go).

// sessionMACContext is what a Session credential's MAC signs before the
// project's name: distinct from every other context, so no other token
// is a Session's, nor the reverse.
const sessionMACContext = "gordon-mcp/v1/ask-session/"

// SessionTokenPrefix starts a Session credential's middle part:
// gmcp1_session-<project>_<MAC>. No identity starts with it, and it is
// no task id, so the MCP server and the run routes refuse the token.
const SessionTokenPrefix = "session-"

// sessionProject is what a project's name holds (event's project name
// pattern). It may hold tokenSep, so a Session credential splits off its
// MAC by the MAC's fixed length, from the end.
var sessionProject = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// maxSessionProject bounds a Session credential's project name.
const maxSessionProject = 128

// ErrBadProject refuses minting a Session credential for a name that is
// no project name.
var ErrBadProject = errors.New("session credential: no project name")

// MintAskFor returns the token of the ask whose request key is request
// (event.ValidCommandKey: the ask command's key, a plan-now's for a
// planning request) on task task (> 0), for the Session of agent (an
// agent name, event.ValidAgent, or "" when the Session's variant is
// none): gmcp1_ask-<task>_<agent|request in base64url>_<MAC>, the MAC
// over the task, the agent and the request under askRequestMACContext.
// It has an ask token's shape, which the Session's hook reads as one: it
// reads any task and creates and updates tasks (askToolNames), and with
// an agent sends the owner's commands for the asked task, recorded as
// agent's. Gordon accepts it only while that ask is delivered and
// unanswered.
func (k *Keyring) MintAskFor(task int64, agent, request string) (string, error) {
	switch {
	case agent != "" && !event.ValidAgent(agent):
		return "", fmt.Errorf("ask token: agent %q is no agent name", agent)
	case !event.ValidCommandKey(request, event.MaxCommandKeyLength):
		return "", fmt.Errorf("ask token: request %q is no command key", request)
	}
	id := strconv.FormatInt(task, 10)
	return tokenPrefix + tokenSep + AskTokenPrefix + id + tokenSep +
		base64.RawURLEncoding.EncodeToString([]byte(agent+askRequestSep+request)) + tokenSep +
		base64.RawURLEncoding.EncodeToString(k.askRequestMAC(id, agent, request)), nil
}

// Turn is the ask a turn's token is minted for: its task, the Session's
// variant, the ask's request key and whether it is a planning request
// (route.AskSpec.PlanRequest, which is the request key then).
type Turn struct {
	Task     int64
	Variant  string
	Request  string
	Planning bool
}

// MintTurn returns the token of turn t's message, the one the ask lane
// puts in it and the ask-token route answers: a planning request's
// planning token (MintPlan), else the ask's own (MintAskFor), naming the
// Session's variant when it is an agent name (store.AskTokenAgent, which
// the ask's state is read by).
func (k *Keyring) MintTurn(t Turn) (string, error) {
	if t.Planning {
		return k.MintPlan(t.Task, t.Variant, t.Request)
	}
	return k.MintAskFor(t.Task, store.AskTokenAgent(t.Variant), t.Request)
}

// authenticateAskFor returns the principal of an ask token tied to its
// ask: task (its id id), agent, request and the token's mac.
func (k *Keyring) authenticateAskFor(task int64, id, agent, request string, mac []byte) (Principal, error) {
	if (agent != "" && !event.ValidAgent(agent)) || !event.ValidCommandKey(request, event.MaxCommandKeyLength) ||
		!hmac.Equal(mac, k.askRequestMAC(id, agent, request)) {
		return Principal{}, errBadToken
	}
	return Principal{Task: task, Ask: true, Agent: agent, Request: request}, nil
}

// MintSession returns the credential of project's ask Session (project
// a project's name): gmcp1_session-<project>_<MAC>, the MAC over the
// project under sessionMACContext, deterministic like an identity token.
// It reaches the session store's ask-token route alone.
func (k *Keyring) MintSession(project string) (string, error) {
	if !validSessionProject(project) {
		return "", fmt.Errorf("%w: %q", ErrBadProject, project)
	}
	return tokenPrefix + tokenSep + SessionTokenPrefix + project + tokenSep +
		base64.RawURLEncoding.EncodeToString(k.sessionMAC(project)), nil
}

// VerifySession returns the project a Session credential (MintSession)
// was minted for; any other token is refused.
func (k *Keyring) VerifySession(token string) (string, error) {
	rest, ok := strings.CutPrefix(token, tokenPrefix+tokenSep+SessionTokenPrefix)
	cut := len(rest) - macLength - len(tokenSep)
	if !ok || cut <= 0 || rest[cut:cut+len(tokenSep)] != tokenSep {
		return "", errBadToken
	}
	project := rest[:cut]
	mac, err := base64.RawURLEncoding.DecodeString(rest[cut+len(tokenSep):])
	if err != nil || !validSessionProject(project) || !hmac.Equal(mac, k.sessionMAC(project)) {
		return "", errBadToken
	}
	return project, nil
}

func validSessionProject(project string) bool {
	return len(project) <= maxSessionProject && sessionProject.MatchString(project)
}

func (k *Keyring) askRequestMAC(id, agent, request string) []byte {
	return k.sign(askRequestMACContext + id + planSep + agent + planSep + request)
}

func (k *Keyring) sessionMAC(project string) []byte { return k.sign(sessionMACContext + project) }
