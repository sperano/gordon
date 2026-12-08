// Package onboard checks the answers of the web app's new-project form
// and writes the task that carries them: onboarding a repository is an
// agent's job in the deployment's repository, which declares the project
// from the answers in its task and opens the pull request the
// deployment's onboard runner applies once merged. Gordon opens no pull
// request itself and holds no token that could.
package onboard

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/profile"
)

// The answers' bounds.
const (
	// MaxNameLength is a repository name's: it names the project and its
	// Kelos Workspace too, a Kubernetes label.
	MaxNameLength = 63
	// MaxDescriptionLength is GitHub's bound on a repository description.
	MaxDescriptionLength = 350
	// MaxTitleLength bounds the project's title.
	MaxTitleLength = 100
	// MaxAgentConfigs and MaxCIChecks bound the lists.
	MaxAgentConfigs = 16
	MaxCIChecks     = 32
	// MaxCICheckLength bounds a CI check's name.
	MaxCICheckLength = 100
)

// The visibilities a new repository takes.
const (
	VisibilityPublic  = "public"
	VisibilityPrivate = "private"
)

// NoLicense is the license answer of a repository without one.
const NoLicense = "none"

// Visibilities and Licenses are what the deployment's onboarding script
// takes for a new repository (its --visibility and --license choices).
var (
	Visibilities = []string{VisibilityPrivate, VisibilityPublic}
	Licenses     = []string{"gpl-3.0", "mit", "apache-2.0", NoLicense}
)

// name is a repository the form onboards: a lowercase DNS label, since
// it also names the project and its Workspace. An AgentConfig is named
// the same way.
var name = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// ErrInvalid wraps every refusal of Validate.
var ErrInvalid = errors.New("invalid new project")

// Answers are the new-project form's.
type Answers struct {
	// Name is the repository's, under the configuration's GitHub owner:
	// the project's and its Workspace's name too.
	Name string
	// Existing says the repository exists and is adopted as it is: its
	// Visibility, License and Description are GitHub's, so the answers
	// give none.
	Existing bool
	// Visibility and License are a new repository's (Visibilities,
	// Licenses); Description its one line, which may be empty.
	Visibility  string
	License     string
	Description string
	// Title is the project's display name; "" is the name.
	Title string
	// Parent is the configured project the new one sits under; "" is a
	// top-level project.
	Parent string
	// AgentConfigs are the stack AgentConfigs of the project's runs, in
	// the order they layer; nil leaves them to the script (detected from
	// an existing repository's files, none for a new one), an empty list
	// is none.
	AgentConfigs []string
	// CIChecks are the CI checks the project's pull requests must pass;
	// nil leaves them to the script (those of an existing repository's
	// latest pull request, none for a new one), an empty list is none.
	CIChecks []string
}

// invalid is a refusal naming the answer it refuses.
func invalid(field, format string, args ...any) error {
	return fmt.Errorf("%w: %s %s", ErrInvalid, field, fmt.Sprintf(format, args...))
}

// Validate checks a against cfg, the routing configuration: every
// refusal wraps ErrInvalid and starts with the answer's name (name,
// visibility, license, description, title, parent, agent_configs,
// ci_checks). What only the deployment's repository knows (whether the
// repository exists, the chart's AgentConfigs, whether the parent is a
// top-level project) is left to its script, which refuses it there.
func Validate(cfg profile.Config, a Answers) error {
	if err := validName(cfg, a.Name); err != nil {
		return err
	}
	if err := validRepository(a); err != nil {
		return err
	}
	switch {
	case a.Title != "" && !oneLine(a.Title, MaxTitleLength):
		return invalid("title", "must be one line of at most %d characters, not starting with -", MaxTitleLength)
	case a.Parent == a.Name:
		return invalid("parent", "%q is the project itself", a.Parent)
	case a.Parent != "" && !configured(cfg, a.Parent):
		return invalid("parent", "%q is not a configured project", a.Parent)
	}
	if err := validConfigs(a.AgentConfigs); err != nil {
		return err
	}
	return validChecks(a.CIChecks)
}

// validName refuses a name that is no lowercase DNS label, or one a
// configured project or repository already has.
func validName(cfg profile.Config, n string) error {
	if len(n) > MaxNameLength || !name.MatchString(n) {
		return invalid("name", "must be 1 to %d characters of a-z 0-9 -, starting and ending with a letter or digit",
			MaxNameLength)
	}
	repo := Repository(cfg, n)
	for _, p := range cfg.Projects {
		if p.Name == n || strings.EqualFold(p.Repository, repo) {
			return invalid("name", "%q is already onboarded (project %s, repository %s)", n, p.Name, p.Repository)
		}
	}
	return nil
}

// validRepository checks the repository's own answers: required and
// known for a new one, absent for an existing one.
func validRepository(a Answers) error {
	if a.Existing {
		if a.Visibility != "" || a.License != "" || a.Description != "" {
			return invalid("visibility", "license and description are read from GitHub for an existing repository: give none")
		}
		return nil
	}
	switch {
	case !slices.Contains(Visibilities, a.Visibility):
		return invalid("visibility", "%q: a new repository takes one of %v", a.Visibility, Visibilities)
	case !slices.Contains(Licenses, a.License):
		return invalid("license", "%q: a new repository takes one of %v", a.License, Licenses)
	case a.Description != "" && !oneLine(a.Description, MaxDescriptionLength):
		return invalid("description", "must be one line of at most %d characters, not starting with -", MaxDescriptionLength)
	}
	return nil
}

// validConfigs refuses more than MaxAgentConfigs, a name that is no
// AgentConfig's and one named twice.
func validConfigs(configs []string) error {
	if len(configs) > MaxAgentConfigs {
		return invalid("agent_configs", "takes at most %d", MaxAgentConfigs)
	}
	for i, c := range configs {
		switch {
		case len(c) > MaxNameLength || !name.MatchString(c):
			return invalid("agent_configs", "%q is not an AgentConfig name (a-z 0-9 -)", c)
		case slices.Contains(configs[:i], c):
			return invalid("agent_configs", "%q is named twice", c)
		}
	}
	return nil
}

// validChecks refuses more than MaxCIChecks, a name that is not one line
// and one named twice.
func validChecks(checks []string) error {
	if len(checks) > MaxCIChecks {
		return invalid("ci_checks", "takes at most %d", MaxCIChecks)
	}
	for i, c := range checks {
		switch {
		case c == "" || !oneLine(c, MaxCICheckLength):
			return invalid("ci_checks", "%q must be one line of 1 to %d characters, not starting with -", c, MaxCICheckLength)
		case slices.Contains(checks[:i], c):
			return invalid("ci_checks", "%q is named twice", c)
		}
	}
	return nil
}

// flagPrefix starts a command-line flag: an answer starting with it could
// be read as one by the script the task's agent runs.
const flagPrefix = "-"

// oneLine reports whether s is valid text of at most limit characters
// on one line that no command line reads as a flag: no control or
// format character (a bidi override shows a reviewer another text than
// the agent reads; the zero-width joiners, which emoji sequences and
// some scripts need, excepted), no Unicode line or paragraph separator,
// no blank at either end, no leading dash, and at least one visible
// character.
func oneLine(s string, limit int) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > limit || strings.TrimSpace(s) != s {
		return false
	}
	return !strings.HasPrefix(s, flagPrefix) && !strings.ContainsFunc(s, unprintable) && strings.ContainsFunc(s, visible)
}

// visible reports a character a reader sees: not a blank, a control
// character or a format character (the joiners included, which show as
// nothing alone).
func visible(r rune) bool {
	return !unicode.IsSpace(r) && !unicode.IsControl(r) && !unicode.In(r, unicode.Cf)
}

// Zero-width joiners: format characters that only join their neighbours
// (an emoji sequence, a Persian or Indic word), which oneLine takes.
const (
	zeroWidthNonJoiner = '\u200c'
	zeroWidthJoiner    = '\u200d'
)

// unprintable reports a character oneLine refuses.
func unprintable(r rune) bool {
	if r == zeroWidthJoiner || r == zeroWidthNonJoiner {
		return false
	}
	return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
}

func configured(cfg profile.Config, project string) bool {
	_, ok := cfg.ProjectNamed(project)
	return ok
}

// Repository is the repository of name under cfg's GitHub owner.
func Repository(cfg profile.Config, name string) string {
	return cfg.Policy.GitHubOwner + "/" + name
}

// KnownAgentConfigs are the AgentConfigs cfg's projects and stack
// reviewers name, sorted: the ones Gordon can offer. The deployment's
// chart may hold others, which only its script knows.
func KnownAgentConfigs(cfg profile.Config) []string {
	out := []string{}
	add := func(c string) {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	for _, p := range cfg.Projects {
		for _, c := range p.AgentConfigs {
			add(c)
		}
	}
	for c := range cfg.StackReviewers {
		add(c)
	}
	slices.Sort(out)
	return out
}
