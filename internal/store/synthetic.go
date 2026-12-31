package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
)

// SyntheticHeader marks an inbox row the worker queued itself; the
// receiver strips nothing it does not store, and no sender sets it.
const SyntheticHeader = event.SyntheticHeader

// Synthetic kinds, the header's value.
const (
	SyntheticRequeue   = "requeue"
	SyntheticReconcile = "reconcile"
	// SyntheticStart is a start command Gordon queued itself (a chain
	// step, a push task's start).
	SyntheticStart = "start"
	// SyntheticNewTaskTitleOnly is the first ask of a task created with
	// no description: its body is the title and the web leaves it out.
	SyntheticNewTaskTitleOnly = "new-task-title-only"
)

// startKeyDigestBytes is how much of a SHA-256 digest a start command's
// idempotency key carries: 128 bits, hex-encoded.
const startKeyDigestBytes = 16

// StartKey is the idempotency key of a start command Gordon queues for
// source (the delivery key of the decision that asks for it):
// event.SyntheticKeyPrefix and a digest of
// source, so the same source queues one command per task, and the key
// stays within the command key's characters and length.
func StartKey(source string) string {
	sum := sha256.Sum256([]byte(source))
	return event.SyntheticKeyPrefix + hex.EncodeToString(sum[:startKeyDigestBytes])
}

// SyntheticNewTask is the first message Gordon queues for a task it
// created (a create-task sent at once): its start or its ask.
const SyntheticNewTask = "new-task"

// StartCommand is the synthetic delivery of Gordon's own start command
// c, which the worker routes like any command; it fails on a command
// Validate refuses.
func StartCommand(c event.Command) (Delivery, error) {
	return syntheticCommand(c, SyntheticStart)
}

// NewTaskCommand is the synthetic delivery of the first message c (a
// start or an ask) of a task Gordon created, which the worker routes
// like any command; it fails on a command Validate refuses.
func NewTaskCommand(c event.Command, titleOnly bool) (Delivery, error) {
	kind := SyntheticNewTask
	if titleOnly {
		kind = SyntheticNewTaskTitleOnly
	}
	return syntheticCommand(c, kind)
}

// syntheticCommand is the delivery of Gordon's own command c on a task,
// marked synthetic of kind.
func syntheticCommand(c event.Command, kind string) (Delivery, error) {
	if err := c.Validate(); err != nil {
		return Delivery{}, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return Delivery{}, fmt.Errorf("%s command: %w", kind, err)
	}
	return Delivery{Source: event.SourceCommand, DeliveryKey: c.DeliveryKey(), RequestKey: c.DeliveryKey(),
		Kind: event.CommandTask, Headers: map[string]string{SyntheticHeader: kind}, Body: raw}, nil
}

type synthTask struct {
	ID        int64 `json:"id"`
	ProjectID int64 `json:"project_id"`
}

type synthData struct {
	Task   synthTask        `json:"task"`
	Gordon *event.Synthetic `json:"gordon,omitempty"`
}

// TaskUpdate is a task update Gordon queues itself (source task): the
// router re-reads the task. It fails on ids the router would refuse (a
// task id that is not positive).
func TaskUpdate(task, project int64, s event.Synthetic) (Delivery, error) {
	return synthetic(SyntheticKind(s), event.TaskUpdateName, synthData{Task: synthTask{task, project}, Gordon: &s})
}

// SyntheticKind is the header value of a synthetic delivery.
func SyntheticKind(s event.Synthetic) string {
	if s.Reconcile != "" {
		return SyntheticReconcile
	}
	return SyntheticRequeue
}

// synthetic parses the body it builds, so its keys are the router's.
func synthetic(kind, name string, data synthData) (Delivery, error) {
	body, err := json.Marshal(map[string]any{"event_name": name, "data": data})
	if err != nil {
		panic(err) // plain structs always marshal
	}
	ev, err := event.ParseTaskUpdate(body)
	if err != nil {
		return Delivery{}, fmt.Errorf("synthetic %s: %w", name, err)
	}
	return Delivery{Source: event.SourceTask, DeliveryKey: ev.DeliveryKey, RequestKey: ev.RequestKey,
		Kind: ev.Kind, Scope: ev.Scope(), Headers: map[string]string{SyntheticHeader: kind}, Body: body}, nil
}

// GitHubSynthetic is a synthetic GitHub delivery of eventName with body,
// for a webhook the GitHub reconciliation found missing: guid makes its
// delivery key (github/delivery/<guid>), so the same recovery is queued
// once. It parses the body it builds, so its keys are the router's.
func GitHubSynthetic(eventName, guid string, body any) (Delivery, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return Delivery{}, fmt.Errorf("synthetic github %s: %w", eventName, err)
	}
	headers := map[string]string{event.GitHubEventHeader: eventName, event.GitHubDeliveryHeader: guid,
		SyntheticHeader: SyntheticReconcile}
	ev, err := event.ParseGitHub(event.Delivery{Source: event.SourceGitHub, Headers: headers, Body: raw})
	if err != nil {
		return Delivery{}, fmt.Errorf("synthetic github %s: %w", eventName, err)
	}
	return Delivery{Source: event.SourceGitHub, DeliveryKey: ev.DeliveryKey, RequestKey: ev.RequestKey,
		Kind: ev.Kind, Scope: ev.Scope(), Headers: headers, Body: raw}, nil
}

// Enqueue stores synthetic deliveries, each unless its key is stored
// already; it returns how many it stored, none when it fails (the
// transaction rolled back).
func (s *Store) Enqueue(ctx context.Context, ds []Delivery) (int, error) {
	n := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		n, err = enqueue(ctx, tx, ds)
		return err
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

func enqueue(ctx context.Context, tx pgx.Tx, ds []Delivery) (int, error) {
	n := 0
	for _, d := range ds {
		tag, err := tx.Exec(ctx, `INSERT INTO inbox (source, delivery_key, request_key, kind, scope, headers, body)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
			string(d.Source), d.DeliveryKey, d.RequestKey, string(d.Kind), d.Scope, d.Headers, d.Body)
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}

// reviewRequests are the synthetic pull_request synchronize deliveries
// a decision's re-review commands ask for. One that does not parse (a
// pull request without a repository or number, which the state read never
// gives) is skipped: retrying the decision cannot fix it.
func reviewRequests(dec route.Decision) []Delivery {
	out := make([]Delivery, 0, len(dec.Reviews))
	for _, rq := range dec.Reviews {
		d, err := GitHubSynthetic(event.GitHubEventPullRequest, rq.GUID,
			event.PullRequestPayload(event.ActionSynchronize, rq.PullRequest))
		if err == nil {
			out = append(out, d)
		}
	}
	return out
}

// requeues are the synthetic deliveries a decision asks for, each naming
// the delivery that asked (and the done blocker, for a task it blocked). A requeue of a task id the router would refuse
// (from relation data) is skipped: retrying the decision cannot fix
// it.
func requeues(dec route.Decision) []Delivery {
	out := make([]Delivery, 0, len(dec.Requeue))
	for _, q := range dec.Requeue {
		d, err := TaskUpdate(q.TaskID, q.ProjectID, event.Synthetic{Requeue: dec.DeliveryKey, Depth: q.Depth,
			Blocker: q.Blocker})
		if err == nil {
			out = append(out, d)
		}
	}
	return out
}

// Queued reports whether the inbox holds a delivery keyed key (a start
// command Gordon queued, whether or not it was decided yet).
func (s *Store) Queued(ctx context.Context, key string) (bool, error) {
	var found bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM inbox WHERE delivery_key = $1)`, key).Scan(&found)
	return found, err
}

// starts are the start commands a decision's families ask for, each
// keyed by the delivery that asked (StartKey). One Validate refuses (a
// task id that is not positive, from relation data) is
// skipped: retrying the decision cannot fix it.
func starts(dec route.Decision) []Delivery {
	var out []Delivery
	for _, fd := range dec.Families {
		for _, s := range fd.Starts {
			d, err := StartCommand(event.Command{Key: StartKey(dec.DeliveryKey), Task: s.TaskID,
				Name: event.CommandStart, Agent: s.Agent, Chain: s.Chain})
			if err == nil {
				out = append(out, d)
			}
		}
	}
	return out
}

// HandledRequests returns which of keys a decision handled.
func (s *Store) HandledRequests(ctx context.Context, keys []string) (map[string]bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT request_key FROM requests WHERE request_key = ANY($1)`, keys)
	if err != nil {
		return nil, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	out := make(map[string]bool, len(found))
	for _, k := range found {
		out[k] = true
	}
	return out, err
}
