package graph

import (
	"context"

	"github.com/sperano/gordon/internal/store"
)

// globalChat is the global chat task, by its Gordon id.
func (r *Resolver) globalChat(ctx context.Context) (*GlobalChat, error) {
	id, _, err := r.Store.GlobalChatTask(ctx)
	if err != nil {
		return nil, err
	}
	return &GlobalChat{ID: ID(id)}, nil
}

// kindOf is task v's kind: the global chat task's, or a task's.
func kindOf(v store.TaskView) TaskKind {
	if v.Row.Origin == store.OriginGlobalChat {
		return TaskKindGlobalChat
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
