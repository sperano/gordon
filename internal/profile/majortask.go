package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// MajorTask opts a repository into Renovate major-upgrade tasks: a pull
// request by Author on Repository carrying Label gets one Vikunja task in
// the project ProjectID per major update it proposes, left in the
// project's default bucket with no label. In an auto-assign project
// (Hollingsworth) vikunja-auto-assign then assigns the agent user, so an
// agent starts only once the owner moves the card to Doing.
type MajorTask struct {
	Repository string `json:"repository"`
	// ProjectID is the Vikunja project the tasks are created in.
	ProjectID int64 `json:"project_id"`
	// Author is the pull requests' GitHub login (renovate[bot]).
	Author string `json:"author"`
	// Label is the label Renovate puts on its major-update pull requests.
	Label string `json:"label"`
}

// UnmarshalJSON decodes a rule into a zero MajorTask, so a key the
// routing file omits stays empty (and is refused) instead of keeping the
// default rule's value that encoding/json leaves in a reused slice
// element, and trims the author and label that routing matches exactly.
func (t *MajorTask) UnmarshalJSON(b []byte) error {
	type plain MajorTask
	var p plain
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return err
	}
	p.Author, p.Label = strings.TrimSpace(p.Author), strings.TrimSpace(p.Label)
	*t = MajorTask(p)
	return nil
}

// Renovate's defaults for a major-task rule.
const (
	RenovateAuthor = "renovate[bot]"
	RenovateMajor  = "major"
)

// hollingsworthProjectID is the Hollingsworth Vikunja project.
const hollingsworthProjectID = 3

// majorTasks are the repositories opted into major-upgrade tasks by
// default: Hollingsworth only.
func majorTasks() []MajorTask {
	return []MajorTask{{Repository: "sperano/hollingsworth", ProjectID: hollingsworthProjectID,
		Author: RenovateAuthor, Label: RenovateMajor}}
}

// ValidateMajorTasks refuses a rule that could never create its tasks: a
// repository that is not owner/name, listed twice or without a
// configured project taking its pull requests (Gordon reads no other
// repository's), an unconfigured target project, or an empty author or
// label.
func (c Config) ValidateMajorTasks() error {
	seen := map[string]bool{}
	for _, t := range c.MajorTasks {
		if seen[t.Repository] {
			return fmt.Errorf("renovate_major_tasks: %q is listed twice", t.Repository)
		}
		seen[t.Repository] = true
		if err := c.validateMajorTask(t); err != nil {
			return fmt.Errorf("renovate_major_tasks: %s: %w", t.Repository, err)
		}
	}
	return nil
}

func (c Config) validateMajorTask(t MajorTask) error {
	if !pushRepository.MatchString(t.Repository) || strings.Contains(t.Repository, "..") {
		return fmt.Errorf("repository is not owner/name")
	}
	if _, ok := c.PRProject(t.Repository); !ok {
		return fmt.Errorf("no configured project takes the repository's pull requests")
	}
	if _, ok := c.Project(t.ProjectID); !ok {
		return fmt.Errorf("project_id %d is not a configured project", t.ProjectID)
	}
	switch {
	case strings.TrimSpace(t.Author) == "":
		return fmt.Errorf("author is required")
	case strings.TrimSpace(t.Label) == "":
		return fmt.Errorf("label is required")
	}
	return nil
}

// MajorTaskOn returns the repository's major-task rule.
func (c Config) MajorTaskOn(repository string) (MajorTask, bool) {
	for _, t := range c.MajorTasks {
		if t.Repository == repository {
			return t, true
		}
	}
	return MajorTask{}, false
}
