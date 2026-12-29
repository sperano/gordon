package graph

import (
	"context"
	"errors"
	"fmt"
)

// ErrProjectChatOff refuses a project's chat where the project has no
// ask Session: no ask could be answered.
var ErrProjectChatOff = errors.New("the project has no ask Session: it has no chat")

// chatProjects are the configured projects with an ask Session, in the
// configuration's order.
func (r *Resolver) chatProjects() []string {
	out := []string{}
	for _, p := range r.Routing.Projects {
		if p.AskSession != nil {
			out = append(out, p.Name)
		}
	}
	return out
}

// openProjectChat is project's chat task, created on its first open,
// with the Session that answers it (its chat agent's); refused for a project not
// configured or without an ask Session.
func (r *Resolver) openProjectChat(ctx context.Context, project string) (*ProjectChat, error) {
	p, ok := r.Routing.ProjectNamed(project)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownProject, project)
	}
	if p.AskSession == nil {
		return nil, fmt.Errorf("%w: %q", ErrProjectChatOff, project)
	}
	id, err := r.Store.ProjectChatTask(ctx, p.Name)
	if err != nil {
		return nil, err
	}
	s, err := r.chatSession(ctx, p)
	if err != nil {
		return nil, err
	}
	return &ProjectChat{ID: ID(id), Project: p.Name, Session: s.Name, Variant: s.Variant}, nil
}
