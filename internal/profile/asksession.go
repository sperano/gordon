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

// AskSession is a project's Kelos Session (kelos.dev Session, in the
// Kelos namespace) that answers its ask-lane messages. A warm Session,
// its worker, credentials and idle policy, is deployed with Kelos;
// Gordon only resumes it when idle-suspended and talks to it. An
// on-demand one (OnDemand) Gordon creates from its template when an ask
// finds none, and Kelos deletes once idle.
type AskSession struct {
	// Name is the Session's name.
	Name string `json:"name"`
	// Variant is the agent variant the Session runs, the author of the
	// replies it records.
	Variant string `json:"variant"`
	// TurnTimeoutSeconds bounds one ask's turn; 0 takes
	// DefaultAskTurnTimeout.
	TurnTimeoutSeconds int `json:"turn_timeout_seconds,omitempty"`
	// OnDemand has Gordon create the Session, from its template in the
	// Kelos namespace's ask-session-templates ConfigMap, when an ask
	// finds none (a project's Sessions only).
	OnDemand bool `json:"on_demand,omitempty"`
}

// TurnTimeout is how long one ask's turn may run.
func (a AskSession) TurnTimeout() time.Duration {
	if a.TurnTimeoutSeconds == 0 {
		return DefaultAskTurnTimeout
	}
	return time.Duration(a.TurnTimeoutSeconds) * time.Second
}

// MaxFanOutSessions is the most Sessions one fan-out asks side by side:
// the project's ask session and at most this many less one
// fan_out_sessions.
const MaxFanOutSessions = 4

// FanOut are the Sessions a fan-out asks, the ask session first, then
// fan_out_sessions in order; none without an ask session.
func (p Project) FanOut() []AskSession {
	if p.AskSession == nil {
		return nil
	}
	return append([]AskSession{*p.AskSession}, p.FanOutSessions...)
}

// OnDemandSessions are the names of the projects' on-demand Sessions,
// ask and fan-out ones (nil without one).
func (c Config) OnDemandSessions() map[string]bool {
	var out map[string]bool
	for _, p := range c.Projects {
		for _, a := range p.FanOut() {
			if !a.OnDemand {
				continue
			}
			if out == nil {
				out = map[string]bool{}
			}
			out[a.Name] = true
		}
	}
	return out
}

// MinFanOutSessions is the fewest Sessions a fan-out asks: fewer is an
// ask.
const MinFanOutSessions = 2

// FansOut says whether the project has enough Sessions for a fan-out.
func (p Project) FansOut() bool { return len(p.FanOut()) >= MinFanOutSessions }

// ValidateAskSessions refuses a project's ask session or fan-out
// session whose name is no Kubernetes object name, whose variant is not
// an agent or whose turn timeout is negative or past
// MaxAskTurnTimeoutSeconds; and fan_out_sessions without ask_session,
// past MaxFanOutSessions, or repeating a Session or a variant (each
// answer is told apart by its agent).
func (c Config) ValidateAskSessions() error {
	if c.GlobalSession != nil {
		if err := c.validGlobalSession(*c.GlobalSession); err != nil {
			return fmt.Errorf("global_session %w", err)
		}
	}
	for _, p := range c.Projects {
		if p.AskSession == nil && len(p.FanOutSessions) > 0 {
			return fmt.Errorf("project %s: fan_out_sessions without ask_session", p.Name)
		}
		all := p.FanOut()
		if len(all) > MaxFanOutSessions {
			return fmt.Errorf("project %s: %d ask sessions, at most %d", p.Name, len(all), MaxFanOutSessions)
		}
		names, variants := map[string]bool{}, map[string]bool{}
		for i, a := range all {
			field := "ask_session"
			if i > 0 {
				field = fmt.Sprintf("fan_out_sessions[%d]", i-1)
			}
			if err := c.validAskSession(a); err != nil {
				return fmt.Errorf("project %s: %s %w", p.Name, field, err)
			}
			if names[a.Name] || variants[a.Variant] {
				return fmt.Errorf("project %s: %s repeats a session name or variant", p.Name, field)
			}
			names[a.Name], variants[a.Variant] = true, true
		}
	}
	return nil
}

func (c Config) validAskSession(a AskSession) error {
	switch {
	case len(a.Name) > maxSessionName || !sessionName.MatchString(a.Name):
		return fmt.Errorf("name %q is not a Kubernetes object name", a.Name)
	case !c.IsAgent(a.Variant):
		return fmt.Errorf("variant %q is not in variants", a.Variant)
	case a.TurnTimeoutSeconds < 0:
		return fmt.Errorf("turn_timeout_seconds %d is negative", a.TurnTimeoutSeconds)
	case a.TurnTimeoutSeconds > MaxAskTurnTimeoutSeconds:
		return fmt.Errorf("turn_timeout_seconds %d is over %d", a.TurnTimeoutSeconds, MaxAskTurnTimeoutSeconds)
	}
	return nil
}
