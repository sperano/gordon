package graph

import (
	"context"
	"errors"
	"fmt"

	"github.com/sperano/gordon/internal/globalsession"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/store"
)

// ErrGlobalSessionUnmanaged refuses a choice of template where Gordon
// does not own the global Session.
var ErrGlobalSessionUnmanaged = errors.New("the global chat's Session has no templates: it is deployed with Kelos")

// ErrUnknownTemplate refuses a choice of a template not configured.
var ErrUnknownTemplate = errors.New("no such global chat template")

// globalChat is the global chat task, by its Gordon id, and its Session
// when Gordon owns it.
func (r *Resolver) globalChat(ctx context.Context) (*GlobalChat, error) {
	id, err := r.Store.GlobalChatTask(ctx)
	if err != nil {
		return nil, err
	}
	chat := &GlobalChat{ID: ID(id)}
	g := r.Routing.GlobalSession
	if g == nil || !g.Managed() {
		return chat, nil
	}
	state, err := r.Store.GlobalSessionState(ctx)
	if err != nil {
		return nil, err
	}
	chat.Session = r.globalChatSession(*g, state)
	return chat, nil
}

// globalChatSession is the Session part of the global chat: the
// templates, the choice and what runs.
func (r *Resolver) globalChatSession(g profile.GlobalSession, state store.GlobalSession) *GlobalChatSession {
	chosen := r.globalTemplate(g.Chosen(state.Template))
	out := &GlobalChatSession{Templates: make([]GlobalChatTemplate, len(g.Templates)), Chosen: &chosen,
		Switching: globalsession.Switching(g, state)}
	for i, t := range g.Templates {
		out.Templates[i] = r.globalTemplate(t)
	}
	if t, ok := g.Template(state.RunningTemplate); ok && state.Running {
		running := r.globalTemplate(t)
		out.Running = &running
	}
	if state.Revision > 0 {
		at := state.UpdatedAt
		out.UpdatedAt = &at
	}
	return out
}

func (r *Resolver) globalTemplate(t profile.SessionTemplate) GlobalChatTemplate {
	return GlobalChatTemplate{Name: t.Name, Variant: t.Variant, Model: r.Routing.Variants[t.Variant].Model}
}

// setGlobalChatTemplate records the owner's choice of template, unless
// it is the one chosen already: the worker's reconcile pass replaces the
// Session.
func (r *Resolver) setGlobalChatTemplate(ctx context.Context, template string) (*GlobalChat, error) {
	g := r.Routing.GlobalSession
	if g == nil || !g.Managed() {
		return nil, ErrGlobalSessionUnmanaged
	}
	if _, ok := g.Template(template); !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownTemplate, template)
	}
	state, err := r.Store.GlobalSessionState(ctx)
	if err != nil {
		return nil, err
	}
	// The template already chosen, the first one included while none was
	// stored, is no new choice: no revision, no replace.
	if g.Chosen(state.Template).Name != template {
		if _, err := r.Store.SetGlobalSessionTemplate(ctx, template, r.Owner); err != nil {
			return nil, err
		}
	}
	return r.globalChat(ctx)
}

// kindOf is task v's kind: the global chat task's, a project's chat
// task's, or a task's.
func kindOf(v store.TaskView) TaskKind {
	switch v.Row.Origin {
	case store.OriginGlobalChat:
		return TaskKindGlobalChat
	case store.OriginProjectChat:
		return TaskKindProjectChat
	}
	return TaskKindTask
}

// globalMessageModes are the reply box's responders on the global chat
// task: an ask alone, none without a global Session (the worker would
// refuse it).
func (r *Resolver) globalMessageModes() []MessageMode {
	if r.Routing.GlobalSession == nil {
		return []MessageMode{}
	}
	return []MessageMode{MessageModeAsk}
}
