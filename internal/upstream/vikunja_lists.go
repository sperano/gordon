package upstream

import (
	"time"

	"github.com/sperano/gordon/internal/event"
)

// TaskPageSize is Vikunja's default and maximum page size.
const TaskPageSize = 50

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
