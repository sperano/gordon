package profile

import (
	"fmt"
	"math"
	"time"
)

// ModeTriage is an alert triage run's mode: read-only, and its profile is
// AlertTriage.Profile alone, never a project's.
const ModeTriage Mode = "triage"

// AlertTriage turns Alertmanager's alerts into cluster-triage runs
// (internal/alerttriage): each batch of new causes gets a Gordon task in
// Project, whose triage run takes Variant (and Effort, when set) with
// the read-only Profile. Off while the routing file has no alert_triage.
type AlertTriage struct {
	Project string `json:"project"`
	Variant string `json:"variant"`
	Effort  string `json:"effort,omitempty"`
	Profile string `json:"profile"`
	// DebounceSeconds is how long the oldest queued cause waits before
	// its batch is made, so a burst of alerts lands in one run.
	DebounceSeconds int `json:"debounce_seconds,omitempty"`
	// CooldownSeconds is how long after a batch took a cause another
	// firing of it starts no run.
	CooldownSeconds int `json:"cooldown_seconds,omitempty"`
	// MaxRunsPerDay bounds the batches of a rolling day.
	MaxRunsPerDay int `json:"max_runs_per_day,omitempty"`
	// MaxCausesPerRun bounds one batch's causes; the rest wait for the
	// next.
	MaxCausesPerRun int `json:"max_causes_per_run,omitempty"`
}

// The alert triage's defaults (the plan's: a 5 min debounce, a 6 h
// cooldown per cause, 12 runs per rolling day).
const (
	DefaultAlertDebounce        = 5 * time.Minute
	DefaultAlertCooldown        = 6 * time.Hour
	DefaultAlertMaxRunsPerDay   = 12
	DefaultAlertMaxCausesPerRun = 25
)

// MaxAlertSeconds bounds debounce_seconds and cooldown_seconds: the
// most seconds a time.Duration holds, so neither wraps negative.
const MaxAlertSeconds = int(math.MaxInt64 / int64(time.Second))

// Debounce is DebounceSeconds, or its default.
func (a AlertTriage) Debounce() time.Duration {
	return seconds(a.DebounceSeconds, DefaultAlertDebounce)
}

// Cooldown is CooldownSeconds, or its default.
func (a AlertTriage) Cooldown() time.Duration {
	return seconds(a.CooldownSeconds, DefaultAlertCooldown)
}

// RunsPerDay is MaxRunsPerDay, or its default.
func (a AlertTriage) RunsPerDay() int { return orDefault(a.MaxRunsPerDay, DefaultAlertMaxRunsPerDay) }

// CausesPerRun is MaxCausesPerRun, or its default.
func (a AlertTriage) CausesPerRun() int {
	return orDefault(a.MaxCausesPerRun, DefaultAlertMaxCausesPerRun)
}

func seconds(n int, fallback time.Duration) time.Duration {
	if n == 0 {
		return fallback
	}
	return time.Duration(n) * time.Second
}

func orDefault(n, fallback int) int {
	if n == 0 {
		return fallback
	}
	return n
}

// ValidateAlertTriage refuses an alert triage whose runs could not
// resolve (an unconfigured project, an unknown variant or effort, a
// profile that is missing or writes) and a negative setting.
func (c Config) ValidateAlertTriage() error {
	a := c.AlertTriage
	if a == nil {
		return nil
	}
	if a.DebounceSeconds < 0 || a.CooldownSeconds < 0 || a.MaxRunsPerDay < 0 || a.MaxCausesPerRun < 0 {
		return fmt.Errorf("alert_triage: debounce_seconds, cooldown_seconds, max_runs_per_day and " +
			"max_causes_per_run must not be negative")
	}
	if a.DebounceSeconds > MaxAlertSeconds || a.CooldownSeconds > MaxAlertSeconds {
		return fmt.Errorf("alert_triage: debounce_seconds and cooldown_seconds must be at most %d", MaxAlertSeconds)
	}
	if a.Profile == "" {
		return fmt.Errorf("alert_triage: profile is required")
	}
	if _, err := c.Resolve(Request{Project: a.Project, Variant: a.Variant, Mode: ModeTriage, Effort: a.Effort}); err != nil {
		return fmt.Errorf("alert_triage: %w", err)
	}
	return nil
}
