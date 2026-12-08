package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/sperano/gordon/internal/event"
)

// TaskCommentsMaxBytes caps the comments one TaskComments read takes in.
const TaskCommentsMaxBytes = 4 << 20

// TaskPageSize is Vikunja's default and maximum page size.
const TaskPageSize = 50

// maxTaskPages bounds one task listing: 2500 tasks.
const maxTaskPages = 50

type vikunjaUser struct {
	Username string `json:"username"`
}

type vikunjaComment struct {
	ID        int64                    `json:"id"`
	Comment   string                   `json:"comment"`
	Author    vikunjaUser              `json:"author"`
	Created   time.Time                `json:"created"`
	Updated   time.Time                `json:"updated"`
	Reactions map[string][]vikunjaUser `json:"reactions"`
}

func (c vikunjaComment) toComment() event.TaskComment {
	out := event.TaskComment{ID: c.ID, Author: c.Author.Username, Body: c.Comment, Created: c.Created}
	for value, users := range c.Reactions {
		if out.Reactions == nil {
			out.Reactions = map[string][]string{}
		}
		for _, u := range users {
			out.Reactions[value] = append(out.Reactions[value], u.Username)
		}
	}
	return out
}

// TaskComments reads every comment of a task, oldest first, with their
// authors: the comments the lifecycle trusts by author (its own notices,
// the owner's requests).
func (v Vikunja) TaskComments(ctx context.Context, id int64) ([]event.TaskComment, error) {
	raw, err := v.Comments(ctx, id, TaskCommentsMaxBytes)
	if err != nil {
		return nil, err
	}
	var items []vikunjaComment
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, &Error{Provider: ProviderVikunja, Class: Invalid, Err: err}
	}
	out := make([]event.TaskComment, len(items))
	for i, c := range items {
		out[i] = c.toComment()
	}
	return out, nil
}

// Tasks lists every task matching a Vikunja filter (GET /tasks, page by
// page until an empty or all-seen page, so a server capping pages below
// TaskPageSize truncates nothing), with their buckets.
func (v Vikunja) Tasks(ctx context.Context, filter string) ([]event.Task, error) {
	expand := []string{"buckets"}
	var out []event.Task
	seen := map[int64]bool{}
	for page := 1; page <= maxTaskPages+1; page++ {
		q := url.Values{"filter": {filter}, "expand": expand,
			"per_page": {strconv.Itoa(TaskPageSize)}, "page": {strconv.Itoa(page)}}
		var items []vikunjaTask
		if err := v.Client.get(ctx, "/tasks", q, &items, nil); err != nil {
			return nil, err
		}
		fresh := 0
		for _, it := range items {
			if !seen[it.ID] {
				seen[it.ID], fresh = true, fresh+1
				out = append(out, it.toTask())
			}
		}
		if fresh == 0 {
			return out, nil
		}
	}
	return nil, &Error{Provider: ProviderVikunja, Class: Invalid, Err: fmt.Errorf("more than %d task pages", maxTaskPages)}
}
