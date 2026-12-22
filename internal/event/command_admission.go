package event

import (
	"regexp"
	"slices"
	"strings"
)

// CommandKeyPattern is what an idempotency key may hold: A-Z a-z 0-9 .
// _ : ~ -, no space or slash, so it reads unambiguously in the delivery
// key. Every channel's key takes it: a command's, a web mutation's and an
// agent write's request id (whose JSON Schema quotes it).
const CommandKeyPattern = `^[A-Za-z0-9._:~-]+$`

// commandKey is CommandKeyPattern compiled.
var commandKey = regexp.MustCompile(CommandKeyPattern)

// ValidCommandKey reports a key of 1 to maxLen of CommandKeyPattern's
// characters: maxLen is the channel's (MaxCommandKeyLength for a stored
// key, less for a key a channel prefixes).
func ValidCommandKey(key string, maxLen int) bool {
	return key != "" && len(key) <= maxLen && commandKey.MatchString(key)
}

// Refusal is why a channel refuses a client's command before storing
// it. Its text is the channel's answer, byte-exact (the /v2/ API's error
// body).
type Refusal string

func (r Refusal) Error() string { return string(r) }

// A client's command refusals, AdmitClientCommand's before Validate's.
const (
	// RefusedAgentCommand refuses a command only an agent (through
	// Gordon's MCP server) or Gordon itself sends: an agent's reply sent
	// by anyone else would be posted as the agent's.
	RefusedAgentCommand Refusal = "that command is an agent's or Gordon's own: agents send theirs through Gordon's MCP server"
	// RefusedWebOnlyCommand refuses a command only the owner's web app
	// sends (WebOnlyCommands): a task's mode.
	RefusedWebOnlyCommand Refusal = "that command is the web app's alone: set a task's mode there"
	// RefusedAgentKey refuses a key starting with AgentKeyPrefix, which
	// agents' commands use.
	RefusedAgentKey Refusal = "idempotency keys starting with " + AgentKeyPrefix + " are reserved for agents' commands"
	// RefusedSyntheticKey refuses a key starting with
	// SyntheticKeyPrefix, which Gordon's own commands use.
	RefusedSyntheticKey Refusal = "idempotency keys starting with " + SyntheticKeyPrefix +
		" are reserved for Gordon's own commands"
	// RefusedWebKey refuses a key starting with WebKeyPrefix, which the
	// web app's commands use: a client's would share their delivery keys.
	RefusedWebKey Refusal = "idempotency keys starting with " + WebKeyPrefix + " are reserved for the web app's commands"
)

// reservedKeyPrefixes are the key prefixes of the channels other than
// a client's, each with its refusal, in the order they are checked.
var reservedKeyPrefixes = []struct {
	prefix  string
	refusal Refusal
}{{AgentKeyPrefix, RefusedAgentKey}, {SyntheticKeyPrefix, RefusedSyntheticKey}, {WebKeyPrefix, RefusedWebKey}}

// AdmitClientCommand reports why a client's task command (the /v2/
// API's) is refused, nil when it may be stored: a command of another
// channel's class (a Refusal), a key with another channel's prefix (a
// Refusal), then Validate's refusal (ErrMalformed).
func AdmitClientCommand(c Command) error {
	if slices.Contains(AgentCommands, c.Name) || slices.Contains(GordonCommands, c.Name) {
		return RefusedAgentCommand
	}
	if slices.Contains(WebOnlyCommands, c.Name) {
		return RefusedWebOnlyCommand
	}
	for _, r := range reservedKeyPrefixes {
		if strings.HasPrefix(c.Key, r.prefix) {
			return r.refusal
		}
	}
	return c.Validate()
}

// Reason is a refusal's text as a channel answers it: Validate's
// without its ErrMalformed prefix, any other error's as is.
func Reason(err error) string {
	return strings.TrimPrefix(err.Error(), ErrMalformed.Error()+": ")
}
