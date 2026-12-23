package profile

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// The alert triage of the hollingsworth routing file, written out.
const (
	triageProfile        = "cluster-triage"
	triageServiceAccount = "kelos-triage"
	triageProject        = "hollingsworth"
)

// triageConfig is Defaults with the alert triage on for hollingsworth.
func triageConfig() Config {
	c := Defaults()
	c.Profiles[triageProfile] = Profile{ServiceAccount: triageServiceAccount, ReadOnly: true,
		Capabilities: []Capability{"github-readonly", "cluster-read"}}
	c.AlertTriage = &AlertTriage{Project: triageProject, Variant: "claude-opus", Profile: triageProfile}
	return c
}

func TestResolveTriage(t *testing.T) {
	got, err := triageConfig().Resolve(Request{Project: triageProject, Variant: "claude-opus", Mode: ModeTriage})
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode != ModeTriage || got.Profile != triageProfile || got.ServiceAccount != triageServiceAccount ||
		!got.ReadOnly || got.Workspace != triageProject+"-readonly" {
		t.Fatalf("triage resolved %+v", got)
	}
}

func TestResolveTriageRefusals(t *testing.T) {
	writing := triageConfig()
	writing.Profiles[triageProfile] = Profile{Capabilities: []Capability{"github-write"}}
	off := triageConfig()
	off.AlertTriage = nil
	cases := map[string]struct {
		c    Config
		req  Request
		code string
	}{
		"a writing profile": {writing, Request{Project: triageProject, Variant: "claude-opus", Mode: ModeTriage},
			CodeReadOnlyViolation},
		"no alert triage": {off, Request{Project: triageProject, Variant: "claude-opus", Mode: ModeTriage},
			CodeNoProfileForMode},
		"another profile asked": {triageConfig(), Request{Project: triageProject, Variant: "claude-opus",
			Mode: ModeTriage, Profile: ProfileDefault}, CodeProfileNotAllowed},
	}
	for name, c := range cases {
		_, err := c.c.Resolve(c.req)
		var e *Error
		if !errors.As(err, &e) || e.Code != c.code {
			t.Errorf("%s: err %v, want code %s", name, err, c.code)
		}
	}
}

func TestValidateAlertTriage(t *testing.T) {
	if err := triageConfig().ValidateAlertTriage(); err != nil {
		t.Fatalf("valid alert triage refused: %v", err)
	}
	if err := Defaults().ValidateAlertTriage(); err != nil {
		t.Fatalf("no alert triage refused: %v", err)
	}
	tooLong := "alert_triage: debounce_seconds and cooldown_seconds must be at most 9223372036"
	cases := map[string]struct {
		edit func(*AlertTriage)
		want string
	}{
		"no profile":        {func(a *AlertTriage) { a.Profile = "" }, "alert_triage: profile is required"},
		"unknown profile":   {func(a *AlertTriage) { a.Profile = "nope" }, CodeUnknownProfile},
		"unknown project":   {func(a *AlertTriage) { a.Project = "nope" }, CodeUnknownProject},
		"unknown variant":   {func(a *AlertTriage) { a.Variant = "nope" }, CodeUnknownVariant},
		"unknown effort":    {func(a *AlertTriage) { a.Effort = "ludicrous" }, CodeUnsupportedEffort},
		"writing profile":   {func(a *AlertTriage) { a.Profile = ProfileDefault }, CodeReadOnlyViolation},
		"negative debounce": {func(a *AlertTriage) { a.DebounceSeconds = -1 }, "must not be negative"},
		"negative limit":    {func(a *AlertTriage) { a.MaxRunsPerDay = -1 }, "must not be negative"},
		"negative cooldown": {func(a *AlertTriage) { a.CooldownSeconds = -1 }, "must not be negative"},
		"negative causes":   {func(a *AlertTriage) { a.MaxCausesPerRun = -1 }, "must not be negative"},
		"huge debounce":     {func(a *AlertTriage) { a.DebounceSeconds = MaxAlertSeconds + 1 }, tooLong},
		"huge cooldown":     {func(a *AlertTriage) { a.CooldownSeconds = MaxAlertSeconds + 1 }, tooLong},
	}
	for name, c := range cases {
		cfg := triageConfig()
		c.edit(cfg.AlertTriage)
		if err := cfg.ValidateAlertTriage(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
	}
}

func TestValidateAlertTriageTakesTheLongestDurations(t *testing.T) {
	cfg := triageConfig()
	cfg.AlertTriage.DebounceSeconds, cfg.AlertTriage.CooldownSeconds = MaxAlertSeconds, MaxAlertSeconds
	if err := cfg.ValidateAlertTriage(); err != nil {
		t.Fatalf("longest durations refused: %v", err)
	}
	want := time.Duration(MaxAlertSeconds) * time.Second
	if d := cfg.AlertTriage.Cooldown(); d != want {
		t.Errorf("cooldown %d, want %d", d, want)
	}
	if d := cfg.AlertTriage.Debounce(); d != want {
		t.Errorf("debounce %d, want %d", d, want)
	}
}

func TestAlertTriageDefaults(t *testing.T) {
	var a AlertTriage
	if a.Debounce() != 5*time.Minute || a.Cooldown() != 6*time.Hour || a.RunsPerDay() != 12 || a.CausesPerRun() != 25 {
		t.Errorf("defaults %s %s %d %d", a.Debounce(), a.Cooldown(), a.RunsPerDay(), a.CausesPerRun())
	}
	a = AlertTriage{DebounceSeconds: 60, CooldownSeconds: 3600, MaxRunsPerDay: 3, MaxCausesPerRun: 5}
	if a.Debounce() != time.Minute || a.Cooldown() != time.Hour || a.RunsPerDay() != 3 || a.CausesPerRun() != 5 {
		t.Errorf("set %s %s %d %d", a.Debounce(), a.Cooldown(), a.RunsPerDay(), a.CausesPerRun())
	}
}
