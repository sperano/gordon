package profile

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// PushTask is a push-trigger rule: a push to Branch of Repository that
// changes a file matching Paths creates one Vikunja task in the project
// ProjectID, titled Title, carrying Labels and assigned to the agent
// user Agent, and moves its card to Doing, where the implementation run
// starts as for any task. While an undone task of the rule exists no
// other is created; once it is done, a branch that moved past the commit
// it recorded creates the next one.
type PushTask struct {
	// Name identifies the rule in its tasks' marker and action keys.
	Name       string `json:"name"`
	Repository string `json:"repository"`
	// Branch is the pushed branch, by exact name.
	Branch string `json:"branch"`
	// Paths are file patterns (`*` and `?` within a segment, `**` across
	// directories); a push matches when a file it changed matches one.
	Paths []string `json:"paths"`
	// ProjectID is the Vikunja project the task is created in: a
	// configured project, so its card in Doing starts a run.
	ProjectID int64 `json:"project_id"`
	// Title and Description (HTML) are the task's, with the placeholders
	// PushTaskPlaceholders replaced.
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	// Agent is the agent user assigned: a configured variant.
	Agent string `json:"agent"`
}

// Placeholders of a push task's title and description.
const (
	PlaceholderShortSHA   = "{short_sha}"
	PlaceholderSHA        = "{sha}"
	PlaceholderRepository = "{repository}"
	PlaceholderBranch     = "{branch}"
)

// pushTaskName is a rule name: it goes into action keys and the marker.
var pushTaskName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,38}[a-z0-9])?$`)

// pushRepository is an owner/name pair; pushBranch a branch name without
// glob characters, a path to the GitHub branch API.
var (
	pushRepository = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	pushBranch     = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
)

// ValidatePushTasks refuses a rule that could not create its task or
// whose task would never start: a missing or repeated name, a repository,
// branch or path pattern that cannot match, an unconfigured project, an
// agent that is not a variant, an empty title, and a label that holds a
// task back from starting (in progress, no agent, chain).
func (c Config) ValidatePushTasks() error {
	seen := map[string]bool{}
	for _, t := range c.PushTasks {
		if !pushTaskName.MatchString(t.Name) {
			return fmt.Errorf("push_tasks: name %q must be [a-z0-9-], at most 40 characters", t.Name)
		}
		if seen[t.Name] {
			return fmt.Errorf("push_tasks: %q is listed twice", t.Name)
		}
		seen[t.Name] = true
		if err := c.validatePushTask(t); err != nil {
			return fmt.Errorf("push_tasks: %s: %w", t.Name, err)
		}
	}
	return nil
}

func (c Config) validatePushTask(t PushTask) error {
	switch {
	case !pushRepository.MatchString(t.Repository) || strings.Contains(t.Repository, ".."):
		return fmt.Errorf("repository %q is not owner/name", t.Repository)
	case !pushBranch.MatchString(t.Branch) || strings.Contains(t.Branch, ".."):
		return fmt.Errorf("branch %q is not a branch name", t.Branch)
	case len(t.Paths) == 0:
		return fmt.Errorf("paths are required")
	case strings.TrimSpace(t.Title) == "":
		return fmt.Errorf("title is required")
	case !c.IsAgent(t.Agent):
		return fmt.Errorf("agent %q is not in variants", t.Agent)
	}
	if _, ok := c.Project(t.ProjectID); !ok {
		return fmt.Errorf("project_id %d is not a configured project", t.ProjectID)
	}
	for _, p := range t.Paths {
		if err := checkPathPattern(p); err != nil {
			return err
		}
	}
	return c.checkPushLabels(t.Labels)
}

// checkPathPattern refuses an empty pattern, `{a,b}` (not matched), an
// empty segment (a leading, trailing or doubled slash: no file path has
// one, so the pattern would never match) and a segment path.Match
// refuses.
func checkPathPattern(p string) error {
	if p == "" || strings.ContainsAny(p, "{}") {
		return fmt.Errorf("path pattern %q is empty or uses {a,b}", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" {
			return fmt.Errorf("path pattern %q has an empty segment", p)
		}
		if _, err := path.Match(seg, ""); err != nil {
			return fmt.Errorf("path pattern %q: %w", p, err)
		}
	}
	return nil
}

func (c Config) checkPushLabels(labels []string) error {
	p := c.Policy
	for _, l := range labels {
		switch {
		case strings.TrimSpace(l) == "":
			return fmt.Errorf("a label is empty")
		case l == p.InProgressLabel, l == p.NoAgentLabel, l == p.ChainLabel:
			return fmt.Errorf("label %q would keep the task from starting", l)
		}
	}
	return nil
}

// PushTasksOn returns the rules on a repository, in configuration order.
func (c Config) PushTasksOn(repository string) []PushTask {
	var out []PushTask
	for _, t := range c.PushTasks {
		if t.Repository == repository {
			out = append(out, t)
		}
	}
	return out
}

// PushTaskNamed returns the rule of a name.
func (c Config) PushTaskNamed(name string) (PushTask, bool) {
	for _, t := range c.PushTasks {
		if t.Name == name {
			return t, true
		}
	}
	return PushTask{}, false
}

// PushTaskProject reports whether a rule creates its tasks in the project.
func (c Config) PushTaskProject(projectID int64) bool {
	for _, t := range c.PushTasks {
		if t.ProjectID == projectID {
			return true
		}
	}
	return false
}
