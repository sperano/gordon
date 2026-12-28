// Package settings derives each project's default settings from the
// trusted routing and dispatch configurations (the seed of the
// project_settings rows) and checks an edit of them against the routing
// configuration: the agent must be a variant, the effort one its runner
// takes, each reviewer a configured one.
package settings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// DefaultMode is a seeded project's default mode: an ask, answered from
// the project's warm Session; a project without an ask_session creates
// the task in do instead (route.newTaskMode).
const DefaultMode = store.ModeAsk

// MaxConcurrencySlots bounds an edited project's concurrency slots.
const MaxConcurrencySlots = 100

// ProjectColors are the named theme colors a project may use besides an
// RGB color (#rrggbb, see ColorPresets): the palette before RGB colors,
// kept so stored names stay valid. An empty color leaves the project
// uncolored.
var ProjectColors = []string{"violet", "teal", "orange", "pink", "blue", "green"}

// ColorPresets are the RGB colors the settings page offers before its
// free picker, in the order it shows them, for a project and for a tag
// alike (a copy of store.ColorPresets, so a write to one never changes
// the other).
var ColorPresets = slices.Clone(store.ColorPresets)

// rgbColor is an RGB project color as an HTML color input gives it.
var rgbColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// ValidColor reports whether c is a project color: empty, a named theme
// color or a lowercase #rrggbb.
func ValidColor(c string) bool {
	return c == "" || slices.Contains(ProjectColors, c) || rgbColor.MatchString(c)
}

// Modes are the default modes a project may set. Ops is never a
// project's default: only the owner's web command gives a task the ops
// mode, with its target (create-task, set-mode).
var Modes = []store.TaskMode{store.ModeAsk, store.ModeDo}

// Seeds are the settings of each project of cfg, in its order: the agent
// is global, the global settings' implementation agent, when it is a
// configured one, else the project's auto-assigned variant (the
// configuration's default variant without one), and the effort that
// variant's; the reviewers are
// the common reviewers then the project's stack reviewers; the slots are
// the agent's variant limit in limits (0, unbounded, for a limit <= 0);
// fix suggestions are on (store.DefaultFixSuggestions). A project named
// twice is seeded once, from its first entry.
func Seeds(cfg profile.Config, limits dispatch.Limits, global string) []store.ProjectSettings {
	var out []store.ProjectSettings
	seen := map[string]bool{}
	for _, p := range cfg.Projects {
		if seen[p.Name] {
			continue
		}
		seen[p.Name] = true
		agent := cmp.Or(cfg.DefaultAgentOf("", global), p.AutoAssignVariant, cfg.DefaultVariant)
		out = append(out, store.ProjectSettings{Project: p.Name, DefaultAgent: agent, DefaultMode: DefaultMode,
			DefaultEffort: cfg.Variants[agent].Effort, Reviewers: reviewers(cfg, p),
			ConcurrencySlots: max(limits.For(agent), 0), FixSuggestions: store.DefaultFixSuggestions})
	}
	return out
}

// reviewers are the names of the common reviewers, then of the stack
// reviewers of p's agent configs, each once.
func reviewers(cfg profile.Config, p profile.Project) []string {
	out := []string{}
	add := func(name string) {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	for _, rv := range cfg.CommonReviewer {
		add(rv.Name)
	}
	for _, stack := range p.AgentConfigs {
		if rv, ok := cfg.StackReviewers[stack]; ok {
			add(rv.Name)
		}
	}
	return out
}

// ErrInvalid wraps every refusal of Validate.
var ErrInvalid = errors.New("invalid project settings")

// Validate checks an edit of a project's settings against cfg; every
// refusal wraps ErrInvalid and names the field.
func Validate(cfg profile.Config, s store.ProjectSettings) error {
	if !ValidColor(s.Color) {
		return fmt.Errorf("%w: color %q: want a lowercase #rrggbb or one of %q", ErrInvalid, s.Color, ProjectColors)
	}
	variant, ok := cfg.Variants[s.DefaultAgent]
	if !ok {
		return fmt.Errorf("%w: default_agent %q is not a configured agent", ErrInvalid, s.DefaultAgent)
	}
	if !slices.Contains(Modes, s.DefaultMode) {
		return fmt.Errorf("%w: default_mode %q: want one of %v", ErrInvalid, s.DefaultMode, Modes)
	}
	if efforts := cfg.Runners[variant.Runner].Efforts; s.DefaultEffort != "" && !slices.Contains(efforts, s.DefaultEffort) {
		return fmt.Errorf("%w: default_effort %q: agent %s takes %q", ErrInvalid, s.DefaultEffort, s.DefaultAgent, efforts)
	}
	if err := validReviewers(cfg, s.Reviewers); err != nil {
		return err
	}
	if s.ConcurrencySlots < 0 || s.ConcurrencySlots > MaxConcurrencySlots {
		return fmt.Errorf("%w: concurrency_slots %d: want 0 (unbounded) to %d", ErrInvalid, s.ConcurrencySlots,
			MaxConcurrencySlots)
	}
	if s.SessionAgents != nil {
		return validSessionAgents(cfg, s.Project, *s.SessionAgents)
	}
	return nil
}

// Update writes a checked edit and returns the stored row:
// store.Store.UpdateProjectSettings, or its conditional form.
type Update func(ctx context.Context, p store.ProjectSettings) (store.ProjectSettings, error)

// Apply is an edit of a project's settings, the one path of the /v2/
// settings route and of the web app's mutation: p, which names its
// project and its editor (UpdatedBy), replaces the project's row through
// update once Validate takes it against cfg. A refusal wraps ErrInvalid
// and writes nothing.
func Apply(ctx context.Context, cfg profile.Config, p store.ProjectSettings, update Update) (store.ProjectSettings, error) {
	if err := Validate(cfg, p); err != nil {
		return store.ProjectSettings{}, err
	}
	return update(ctx, p)
}

// validReviewers refuses a reviewer name that is not configured (common
// or stack) or named twice.
func validReviewers(cfg profile.Config, names []string) error {
	known := map[string]bool{}
	for _, rv := range cfg.CommonReviewer {
		known[rv.Name] = true
	}
	for _, rv := range cfg.StackReviewers {
		known[rv.Name] = true
	}
	for i, name := range names {
		if !known[name] {
			return fmt.Errorf("%w: reviewer %q is not a configured reviewer", ErrInvalid, name)
		}
		if slices.Contains(names[:i], name) {
			return fmt.Errorf("%w: reviewer %q is named twice", ErrInvalid, name)
		}
	}
	return nil
}
