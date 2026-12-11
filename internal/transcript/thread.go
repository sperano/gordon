package transcript

import (
	"context"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/store"
)

// ThreadStore reads a task's messages (store.Store.TaskThread).
type ThreadStore interface {
	TaskThread(ctx context.Context, vikunjaID int64) ([]store.TranscriptRecord, error)
}

// Thread reads a task's messages as the router and the lifecycle read a
// Vikunja task's comments (Comments), from Gordon's transcript: Gordon
// posts its notices and the agents' replies there, never on Vikunja.
type Thread struct {
	Store ThreadStore
	// Service is Gordon's Vikunja user, the author of its notices.
	Service string
}

// TaskComments are the messages of Vikunja task id, oldest first.
func (t Thread) TaskComments(ctx context.Context, id int64) ([]event.TaskComment, error) {
	rs, err := t.Store.TaskThread(ctx, id)
	if err != nil {
		return nil, err
	}
	return Comments(rs, t.Service), nil
}

// Comments are the thread's messages rs (store.ThreadKinds) as comments,
// read as a Vikunja comment of the same author and text would be:
//
//   - A Vikunja comment keeps its id (from its key, CommentKey) and its
//     HTML; an agent reply Gordon's user posted for an agent is Gordon's
//     user's again, as Vikunja lists it.
//   - A notice Gordon recorded (source gordon) is by service, whoever
//     the entry names: only Gordon writes such an entry. A Markdown
//     notice is rendered to HTML with its raw HTML dropped (Markdown
//     keeps it as written); an HTML one, recorded before notices were
//     Markdown, is kept.
//   - Any other message Gordon recorded (an agent's reply, the owner's
//     message) is Markdown, rendered to HTML with its raw HTML dropped
//     (Markdown keeps it as written):
//     no such text can carry a marker a notice is recognized by. It is
//     never Gordon's user's (its author is dropped if it names that
//     user), so no text an agent wrote reads as Gordon's notice.
//
// A message Gordon recorded has Entry set and no ID; GitHub's are left
// out.
func Comments(rs []store.TranscriptRecord, service string) []event.TaskComment {
	out := make([]event.TaskComment, 0, len(rs))
	for _, r := range rs {
		c := event.TaskComment{Author: r.Author, Body: r.Body, Created: r.At}
		switch r.Source {
		case store.SourceVikunja:
			id, ok := commentID(r.Key)
			if !ok {
				continue
			}
			c.ID = id
			if _, agent := notice.AgentReplyBy(service, service, r.Body); agent && r.Kind == store.KindAgentReply {
				c.Author = service
			}
		case store.SourceGordon:
			c.Entry = r.ID
			switch {
			case r.Kind == store.KindNotice:
				c.Author, c.Body = service, notice.HTML(r.Body)
				if !notice.IsHTMLBody(r.Body) {
					c.Markdown = r.Body
				}
			case c.Author == service: // never Gordon's notice
				c.Author, c.Body, c.Markdown = "", notice.Markdown(r.Body), r.Body
			default:
				c.Body, c.Markdown = notice.Markdown(r.Body), r.Body
			}
		default:
			continue
		}
		out = append(out, c)
	}
	return out
}

// commentID is the Vikunja comment id of a comment entry's key.
func commentID(key string) (int64, bool) {
	s, ok := strings.CutPrefix(key, commentKeyPrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}
