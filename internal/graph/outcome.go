package graph

import (
	"context"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/transcript"
)

// commandOutcome is what the transcript of task id says of the command a
// mutation stored on it under key: its refusal notice (keyed by the
// command and transcript.RefusalKeySuffix, its detail the verdict and
// the reason), else its entry, else nothing yet.
func (r *Resolver) commandOutcome(ctx context.Context, id ID, key string) (*CommandOutcome, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	task, err := r.vikunjaID(ctx, id, ErrNoTask)
	if err != nil {
		return nil, err
	}
	command := event.Command{Key: event.WebKeyPrefix + key, Task: task}.DeliveryKey()
	refused := command + transcript.RefusalKeySuffix
	entries, err := r.Store.EntriesByKey(ctx, []string{command, refused})
	if err != nil {
		return nil, err
	}
	out := &CommandOutcome{State: CommandStateWaiting}
	for _, e := range entries {
		if e.Key != refused {
			out.State = CommandStateRecorded
			continue
		}
		verdict, reason, _ := strings.Cut(e.Detail, " ")
		if reason == "" {
			reason = verdict
		}
		return &CommandOutcome{State: CommandStateRefused, Unchanged: verdict == transcript.VerdictUnchanged, Reason: &reason}, nil
	}
	return out, nil
}
