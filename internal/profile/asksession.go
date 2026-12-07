package profile

import (
	"fmt"
	"math"
	"regexp"
	"time"
)

// DefaultAskTurnTimeout is how long an ask-lane turn may run when the
// project's AskSession sets no timeout: past it, Gordon interrupts it.
const DefaultAskTurnTimeout = 30 * time.Minute

// MaxAskTurnTimeoutSeconds is the largest turn_timeout_seconds: the
// longest time.Duration in whole seconds (a larger one overflows).
const MaxAskTurnTimeoutSeconds = int(math.MaxInt64 / int64(time.Second))

// maxSessionName is a Kubernetes object name's length limit (DNS-1123
// subdomain).
const maxSessionName = 253

// sessionName is a DNS-1123 subdomain: what a Session's name may be.
var sessionName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)

// AskSession is a project's warm Kelos Session (kelos.dev Session, in
// the Kelos namespace) that answers its ask-lane messages. The Session
// itself, its worker, credentials and idle policy, is deployed with
// Kelos; Gordon only resumes it when idle-suspended and talks to it.
type AskSession struct {
	// Name is the Session's name.
	Name string `json:"name"`
	// Variant is the agent variant the Session runs, the author of the
	// replies it records.
	Variant string `json:"variant"`
	// TurnTimeoutSeconds bounds one ask's turn; 0 takes
	// DefaultAskTurnTimeout.
	TurnTimeoutSeconds int `json:"turn_timeout_seconds,omitempty"`
}

// TurnTimeout is how long one ask's turn may run.
func (a AskSession) TurnTimeout() time.Duration {
	if a.TurnTimeoutSeconds == 0 {
		return DefaultAskTurnTimeout
	}
	return time.Duration(a.TurnTimeoutSeconds) * time.Second
}

// ValidateAskSessions refuses a project's ask session whose name is no
// Kubernetes object name, whose variant is not an agent or whose turn
// timeout is negative or past MaxAskTurnTimeoutSeconds.
func (c Config) ValidateAskSessions() error {
	for _, p := range c.Projects {
		a := p.AskSession
		if a == nil {
			continue
		}
		switch {
		case len(a.Name) > maxSessionName || !sessionName.MatchString(a.Name):
			return fmt.Errorf("project %s: ask_session name %q is not a Kubernetes object name", p.Name, a.Name)
		case !c.IsAgent(a.Variant):
			return fmt.Errorf("project %s: ask_session variant %q is not in variants", p.Name, a.Variant)
		case a.TurnTimeoutSeconds < 0:
			return fmt.Errorf("project %s: ask_session turn_timeout_seconds %d is negative", p.Name, a.TurnTimeoutSeconds)
		case a.TurnTimeoutSeconds > MaxAskTurnTimeoutSeconds:
			return fmt.Errorf("project %s: ask_session turn_timeout_seconds %d is over %d", p.Name, a.TurnTimeoutSeconds,
				MaxAskTurnTimeoutSeconds)
		}
	}
	return nil
}
