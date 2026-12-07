package graph

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

// MaxCommandKeyLength is the longest key a mutation takes: the stored
// key is event.WebKeyPrefix and it, within event.MaxCommandKeyLength.
const MaxCommandKeyLength = event.MaxCommandKeyLength - len(event.WebKeyPrefix)

// commandKey is what a mutation's key may hold, as a /v2/ command's.
var commandKey = regexp.MustCompile(`^[A-Za-z0-9._:~-]+$`)

// ErrBadKey refuses a mutation's key outside commandKey's characters or
// 1 to MaxCommandKeyLength long.
var ErrBadKey = fmt.Errorf("key must be 1 to %d characters of A-Z a-z 0-9 . _ : ~ -", MaxCommandKeyLength)

// ErrNoTask refuses a command on a task that does not exist.
var ErrNoTask = errors.New("no such task")

// command stores the web app's command name on task id under the
// client's key and answers its receipt.
func (r *Resolver) command(ctx context.Context, name event.CommandName, id ID, key string) (*CommandReceipt, error) {
	if len(key) > MaxCommandKeyLength || !commandKey.MatchString(key) {
		return nil, ErrBadKey
	}
	v, err := r.Store.TaskView(ctx, int64(id))
	if errors.Is(err, store.ErrNoTask) {
		return nil, ErrNoTask
	}
	if err != nil {
		return nil, err
	}
	c := event.Command{Key: event.WebKeyPrefix + key, Task: v.Row.VikunjaID, Name: name}
	_, dup, err := r.Store.AcceptWebCommand(ctx, c)
	if err != nil {
		return nil, err
	}
	return &CommandReceipt{Task: id, Command: string(name), Duplicate: dup}, nil
}
