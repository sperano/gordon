package upstream

import (
	"github.com/sperano/gordon/internal/event"
)

// Vikunja reads Vikunja tasks: the import's reader (gordon
// import-vikunja), the only part of Gordon that still reads Vikunja.
type Vikunja struct{ Client *Client }

type vikunjaTask struct {
	ID          int64  `json:"id"`
	ProjectID   int64  `json:"project_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Done        bool   `json:"done"`
	Labels      []struct {
		Title     string `json:"title"`
		CreatedBy *struct {
			Username string `json:"username"`
		} `json:"created_by"`
	} `json:"labels"`
	Assignees []struct {
		Username string `json:"username"`
	} `json:"assignees"`
	Buckets []struct {
		Title string `json:"title"`
	} `json:"buckets"`
	Index     int64 `json:"index"`
	CreatedBy *struct {
		Username string `json:"username"`
	} `json:"created_by"`
	RelatedTasks map[string][]event.Related `json:"related_tasks"`
}

// Vikunja's related_tasks keys of the relations the import reads.
const (
	relationBlocked    = "blocked"
	relationBlocking   = "blocking"
	relationSubtask    = "subtask"
	relationParentTask = "parenttask"
	relationRelated    = "related"
)

// toTask converts an API task; Buckets is never nil.
func (raw vikunjaTask) toTask() event.Task {
	t := event.Task{ID: raw.ID, ProjectID: raw.ProjectID, Title: raw.Title, Description: raw.Description,
		Done: raw.Done, Buckets: []string{}, Index: raw.Index}
	if raw.CreatedBy != nil {
		t.CreatedBy = raw.CreatedBy.Username
	}
	for _, l := range raw.Labels {
		t.Labels = append(t.Labels, l.Title)
		if l.CreatedBy != nil && l.CreatedBy.Username != "" {
			if t.LabelCreators == nil {
				t.LabelCreators = map[string][]string{}
			}
			t.LabelCreators[l.Title] = append(t.LabelCreators[l.Title], l.CreatedBy.Username)
		}
	}
	for _, a := range raw.Assignees {
		t.Assignees = append(t.Assignees, a.Username)
	}
	for _, b := range raw.Buckets {
		t.Buckets = append(t.Buckets, b.Title)
	}
	t.Relations = event.Relations{
		BlockedBy: raw.RelatedTasks[relationBlocked], Blocking: raw.RelatedTasks[relationBlocking],
		Subtasks: raw.RelatedTasks[relationSubtask], Parents: raw.RelatedTasks[relationParentTask],
		Related: raw.RelatedTasks[relationRelated],
	}
	return t
}
