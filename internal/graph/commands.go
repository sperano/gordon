package graph

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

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

// ErrNoOtherTask refuses a setRelation to a task that does not exist.
var ErrNoOtherTask = errors.New("no such other task")

// ErrUnknownProject refuses a createTask in a project the routing
// configuration does not name.
var ErrUnknownProject = errors.New("no such project")

// ErrBadCommand starts the refusal of a command's arguments the /v2/ API
// refuses too (event.Command.Validate): its reason follows.
var ErrBadCommand = errors.New("bad command")

// messageCommands are the command each message mode sends.
var messageCommands = map[MessageMode]event.CommandName{MessageModeAsk: event.CommandAsk,
	MessageModeFanOut: event.CommandFanOut}

// ErrFanOutOff refuses a fan-out on a task whose project has fewer than
// two ask Sessions: it would be an ask.
var ErrFanOutOff = errors.New("fan-out needs two ask sessions: the task's project has fewer")

// relationKinds are the command relation kind of each schema kind.
var relationKinds = map[RelationKind]event.RelationKind{RelationKindParent: event.RelationParent,
	RelationKindSubtask: event.RelationSubtask, RelationKindBlockedBy: event.RelationBlockedBy,
	RelationKindBlocking: event.RelationBlocking, RelationKindRelated: event.RelationRelated}

// checkKey refuses a key outside commandKey's characters or 1 to
// MaxCommandKeyLength long.
func checkKey(key string) error {
	if len(key) > MaxCommandKeyLength || !commandKey.MatchString(key) {
		return ErrBadKey
	}
	return nil
}

// badCommand is Validate's refusal err as ErrBadCommand, with its reason.
func badCommand(err error) error {
	return fmt.Errorf("%w: %s", ErrBadCommand, strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": "))
}

// vikunjaID is the Vikunja id of the task id; missing when there is no
// such task.
func (r *Resolver) vikunjaID(ctx context.Context, id ID, missing error) (int64, error) {
	v, err := r.Store.TaskView(ctx, int64(id))
	if errors.Is(err, store.ErrNoTask) {
		return 0, missing
	}
	if err != nil {
		return 0, err
	}
	return v.Row.VikunjaID, nil
}

// command stores the web app's command c on task id under the client's
// key and answers its receipt: c names the command and its arguments,
// the key and the task are filled in here.
func (r *Resolver) command(ctx context.Context, id ID, key string, c event.Command) (*CommandReceipt, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	task, err := r.vikunjaID(ctx, id, ErrNoTask)
	if err != nil {
		return nil, err
	}
	c.Key, c.Task = event.WebKeyPrefix+key, task
	dup, err := r.accept(ctx, c)
	if err != nil {
		return nil, err
	}
	return &CommandReceipt{Task: id, Command: string(c.Name), Duplicate: dup}, nil
}

// accept stores c once Validate takes it; dup is its key already stored.
func (r *Resolver) accept(ctx context.Context, c event.Command) (bool, error) {
	if err := c.Validate(); err != nil {
		return false, badCommand(err)
	}
	_, dup, err := r.Store.AcceptWebCommand(ctx, c)
	return dup, err
}

// startTask stores a start, assigning agent when the task has none.
func (r *Resolver) startTask(ctx context.Context, id ID, key string, agent *string) (*CommandReceipt, error) {
	c := event.Command{Name: event.CommandStart}
	if agent != nil {
		c.Agent = *agent
	}
	return r.command(ctx, id, key, c)
}

// setRelation stores a set-relation of task id to task other.
func (r *Resolver) setRelation(ctx context.Context, id ID, key string, kind RelationKind, other ID, remove *bool) (*CommandReceipt, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	o, err := r.vikunjaID(ctx, other, ErrNoOtherTask)
	if err != nil {
		return nil, err
	}
	rel := &event.CommandRelation{Kind: relationKinds[kind], Other: o, Remove: remove != nil && *remove}
	return r.command(ctx, id, key, event.Command{Name: event.CommandSetRelation, Relation: rel})
}

// retract stores a retract of the task's queued messages (only the one
// answering Vikunja comment comment, when given).
func (r *Resolver) retract(ctx context.Context, id ID, key string, comment *ID) (*CommandReceipt, error) {
	c := event.Command{Name: event.CommandRetract}
	if comment != nil {
		c.Comment = int64(*comment)
	}
	return r.command(ctx, id, key, c)
}

// sendMessage stores the owner's message text to the responder of mode.
func (r *Resolver) sendMessage(ctx context.Context, id ID, key string, mode MessageMode, text string) (*CommandReceipt, error) {
	name, ok := messageCommands[mode]
	if !ok {
		return nil, fmt.Errorf("%w: unknown message mode %q", ErrBadCommand, mode)
	}
	if name == event.CommandFanOut {
		if err := r.checkFanOut(ctx, id); err != nil {
			return nil, err
		}
	}
	return r.command(ctx, id, key, event.Command{Name: name, Text: text})
}

// checkFanOut refuses a fan-out on a task of a project with fewer than
// two ask Sessions, or on no task. The worker refuses it too (the
// routing file may change between the two).
func (r *Resolver) checkFanOut(ctx context.Context, id ID) error {
	v, err := r.Store.TaskView(ctx, int64(id))
	switch {
	case errors.Is(err, store.ErrNoTask):
		return ErrNoTask
	case err != nil:
		return err
	case !slices.Contains(r.FanOutProjects, v.Row.Project):
		return ErrFanOutOff
	}
	return nil
}

// createTask stores a create-task in project, which the routing
// configuration must name (Resolver.Projects).
func (r *Resolver) createTask(ctx context.Context, project, key, title string, description *string) (*CreateTaskReceipt, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	if !slices.Contains(r.Projects, project) {
		return nil, ErrUnknownProject
	}
	nt := &event.CommandSubtask{Title: title}
	if description != nil {
		nt.Description = *description
	}
	c := event.Command{Key: event.WebKeyPrefix + key, Name: event.CommandCreateTask, Project: project, NewTask: nt}
	dup, err := r.accept(ctx, c)
	if err != nil {
		return nil, err
	}
	return &CreateTaskReceipt{Project: project, Command: string(c.Name), Duplicate: dup}, nil
}
