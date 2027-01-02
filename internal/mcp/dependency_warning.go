package mcp

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/event"
)

// afterMergedGap bounds the text between "after" and "is merged" that
// still reads as one dependency.
const afterMergedGap = 120

// minCueTitleLength is the shortest title (in characters) whose mention
// in a description reads as a dependency: a shorter one ("Fix") matches
// ordinary words.
const minCueTitleLength = 8

// dependencyPhrases are the phrases that read like a dependency, by the
// label a warning names them with, in the order it names them.
var dependencyPhrases = []struct {
	label string
	re    *regexp.Regexp
}{
	{`"depends on"`, regexp.MustCompile(`(?i)\bdepends on\b`)},
	{`"blocked by"`, regexp.MustCompile(`(?i)\bblocked by\b`)},
	{`"after … is merged"`, regexp.MustCompile(fmt.Sprintf(
		`(?i)\bafter\b[^.\n]{0,%d}?\b(?:is|are|gets|get|has been|have been|was|were) merged\b`, afterMergedGap))},
}

// The warnings of a dependency no relation records: create_task's, and
// one subtask's of create_subtasks (joined with "; ").
const (
	createTaskWarning = "the description reads like a dependency (%s) but no relation records it: pass blocked_by " +
		"or blocking (Gordon task ids, or the request_id of an earlier create_task) or relation blocked_by, so " +
		"Gordon holds the task until the other is done"
	subtaskWarning = "subtask %d's description reads like a dependency (%s) but it has no blocked_by: list the " +
		"earlier subtasks it waits for, or relate it with set_relation once created"
)

// titledTask is a task whose title, mentioned in a description, reads
// like a dependency on it.
type titledTask struct {
	label string
	title string
}

// dependencyCues are the labels of what in description reads like a
// dependency: the phrases, then the titles of tasks, in their order.
func dependencyCues(description string, tasks []titledTask) []string {
	var cues []string
	for _, p := range dependencyPhrases {
		if p.re.MatchString(description) {
			cues = append(cues, p.label)
		}
	}
	lower := strings.ToLower(description)
	for _, t := range tasks {
		if utf8.RuneCountInString(t.title) >= minCueTitleLength && strings.Contains(lower, strings.ToLower(t.title)) {
			cues = append(cues, fmt.Sprintf("the title of %s (%q)", t.label, t.title))
		}
	}
	return cues
}

// relatedTitles are the tasks related to Gordon task own (0: none), by
// Gordon id, own excluded. A failed read only loses the title cues: the
// warning never refuses a call.
func (s *Server) relatedTitles(ctx context.Context, own int64) []titledTask {
	if own == 0 {
		return nil
	}
	related, err := s.reads.Store.TaskRelationsOf(ctx, own)
	if err != nil {
		s.log.Warn("mcp read failed", "read", "task relations", "err", err)
		return nil
	}
	out := make([]titledTask, 0, len(related))
	for _, r := range related {
		if r.ID != own {
			out = append(out, titledTask{label: fmt.Sprintf("task %d", r.ID), title: r.Row.Title})
		}
	}
	return out
}

// dependencyWarning is create_task's warning: its description reads
// like a dependency (a phrase, or the title of a task related to Gordon
// task own) and the call sets no relation that records one; "" else.
func (s *Server) dependencyWarning(ctx context.Context, own int64, description string, related bool) string {
	if related || strings.TrimSpace(description) == "" {
		return ""
	}
	cues := dependencyCues(description, s.relatedTitles(ctx, own))
	if len(cues) == 0 {
		return ""
	}
	return fmt.Sprintf(createTaskWarning, strings.Join(cues, ", "))
}

// subtasksWarning is create_subtasks' warning: for each subtask without
// blocked_by whose description reads like a dependency (a phrase, the
// title of a task related to Gordon task own, or another subtask's of
// the call), one warning, joined; "" when none.
func (s *Server) subtasksWarning(ctx context.Context, own int64, items []event.CommandNewSubtask) string {
	var related []titledTask
	read := false
	var out []string
	for i, it := range items {
		if len(it.BlockedBy) > 0 || strings.TrimSpace(it.Description) == "" {
			continue
		}
		if !read {
			related, read = s.relatedTitles(ctx, own), true
		}
		tasks := related
		for j, o := range items {
			if j != i {
				tasks = append(tasks[:len(tasks):len(tasks)], titledTask{label: fmt.Sprintf("subtask %d", j),
					title: o.Title})
			}
		}
		if cues := dependencyCues(it.Description, tasks); len(cues) > 0 {
			out = append(out, fmt.Sprintf(subtaskWarning, i, strings.Join(cues, ", ")))
		}
	}
	return strings.Join(out, "; ")
}
