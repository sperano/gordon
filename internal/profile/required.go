package profile

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// ValidateRequired refuses a routing configuration that lacks a key
// Gordon cannot route or dispatch without, or that names a runner,
// variant or profile it does not define. Gordon decodes the routing file
// onto an empty configuration, so nothing the file omits is filled in:
// an omission is refused here, at start, rather than by the first run
// that needs it. Keys whose absence means "off" (ops profiles, sessions,
// push tasks, major tasks, a project's auto-assign agent) stay optional.
func (c Config) ValidateRequired() error {
	for _, check := range []func() error{c.requireTopLevel, c.requireVariantRunners,
		c.requireProjects, c.requireReviewers, c.requirePolicy} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) requireTopLevel() error {
	switch {
	case c.Version == "":
		return errors.New("version is required: every run records it")
	case len(c.Runners) == 0:
		return errors.New("runners is required")
	case len(c.Variants) == 0:
		return errors.New("variants is required")
	case len(c.Profiles) == 0:
		return errors.New("profiles is required")
	case len(c.Projects) == 0:
		return errors.New("projects is required")
	case c.DefaultVariant == "":
		return errors.New("default_variant is required")
	case !c.IsAgent(c.DefaultVariant):
		return fmt.Errorf("default_variant %q is not in variants", c.DefaultVariant)
	case c.ReviewProfile == "":
		return errors.New("review_profile is required")
	}
	if _, ok := c.Profiles[c.ReviewProfile]; !ok {
		return fmt.Errorf("review_profile %q is not in profiles", c.ReviewProfile)
	}
	return nil
}

// requireVariantRunners refuses a variant whose runner is not defined,
// in name order so the error reported is stable.
func (c Config) requireVariantRunners() error {
	for _, name := range slices.Sorted(maps.Keys(c.Variants)) {
		if runner := c.Variants[name].Runner; !c.hasRunner(runner) {
			return fmt.Errorf("variants: %s: runner %q is not in runners", name, runner)
		}
	}
	return nil
}

func (c Config) hasRunner(name string) bool {
	_, ok := c.Runners[name]
	return ok
}

func (c Config) requireProjects() error {
	for i, p := range c.Projects {
		switch {
		case p.Name == "":
			return fmt.Errorf("projects[%d]: name is required", i)
		case p.Workspace == "":
			return fmt.Errorf("projects: %s: workspace is required", p.Name)
		case p.Repository == "":
			return fmt.Errorf("projects: %s: repository is required", p.Name)
		}
		if err := c.requireProjectProfiles(p); err != nil {
			return fmt.Errorf("projects: %s: %w", p.Name, err)
		}
	}
	return nil
}

// requireProjectProfiles refuses a mode's default or allowed profile
// that is not defined, in mode order so the error reported is stable. A
// key of a removed mode (discuss) is never resolved, so it is not
// checked.
func (c Config) requireProjectProfiles(p Project) error {
	for _, mode := range slices.Sorted(maps.Keys(p.Profiles)) {
		if name := p.Profiles[mode]; slices.Contains(modes, mode) && !c.hasProfile(name) {
			return fmt.Errorf("profiles %s: %q is not in profiles", mode, name)
		}
	}
	for _, mode := range slices.Sorted(maps.Keys(p.Allowed)) {
		for _, name := range p.Allowed[mode] {
			if slices.Contains(modes, mode) && !c.hasProfile(name) {
				return fmt.Errorf("allowed %s: %q is not in profiles", mode, name)
			}
		}
	}
	return nil
}

func (c Config) hasProfile(name string) bool {
	_, ok := c.Profiles[name]
	return ok
}

// requireReviewers refuses a common or stack reviewer whose variant is
// not defined: its review runs could never resolve.
func (c Config) requireReviewers() error {
	for _, r := range c.CommonReviewer {
		if !c.IsAgent(r.Variant) {
			return fmt.Errorf("common_reviewers: %s: variant %q is not in variants", r.Name, r.Variant)
		}
	}
	for _, stack := range slices.Sorted(maps.Keys(c.StackReviewers)) {
		if r := c.StackReviewers[stack]; !c.IsAgent(r.Variant) {
			return fmt.Errorf("stack_reviewers: %s: variant %q is not in variants", stack, r.Variant)
		}
	}
	return nil
}

// requirePolicy refuses an empty policy identity routing keys on: the
// owner, the owner's GitHub login, the request trigger and the pull
// request authors (without them every agent pull request is ignored).
func (c Config) requirePolicy() error {
	switch p := c.Policy; {
	case p.Owner == "":
		return errors.New("policy owner is required")
	case p.GitHubOwner == "":
		return errors.New("policy github_owner is required")
	case p.Trigger == "":
		return errors.New("policy trigger is required")
	case len(p.PullRequestAuthors) == 0:
		return errors.New("policy pull_request_authors is required: agent pull requests are recognised by their author")
	}
	return nil
}
