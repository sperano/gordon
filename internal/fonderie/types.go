// Package fonderie reads fonderie, the image build queue, for the web
// mode: its snapshot of every queue and builder (GET /api/v1/queues), its
// event stream of snapshots (GET /api/v1/events), followed with
// reconnection by a Relay that keeps the latest one and says when
// fonderie is down, and its cancel route (DELETE /api/v1/builds/{id}).
// The types follow fonderie's DEPLOYMENT.md "JSON shapes"; vigie's relay
// (sperano/vigie internal/builds) is what this replaces.
package fonderie

import (
	"encoding/json"
	"errors"
	"time"
)

// Snapshot is GET /api/v1/queues and every event of GET /api/v1/events.
type Snapshot struct {
	GeneratedAt time.Time `json:"generatedAt"`
	// Builders is nil when fonderie's builder probes are off, empty until
	// their first round ends.
	Builders []Builder `json:"builders,omitempty"`
	Queues   []Queue   `json:"queues"`
}

// Queue is one (image, environment) key.
type Queue struct {
	Image       string  `json:"image"`
	Environment string  `json:"environment"`
	Running     *Build  `json:"running"`  // nil when none runs
	Pending     []Build `json:"pending"`  // in start order
	Finished    []Build `json:"finished"` // the last 10, newest first
}

// Build is one build request; optional fields are empty when unset.
// State, Kind and Source are strings, not enums: a value a newer
// fonderie adds passes through.
type Build struct {
	ID          string          `json:"id"`
	Image       string          `json:"image"`
	Environment string          `json:"environment"`
	Kind        string          `json:"kind"` // manual or branch-head
	Ref         string          `json:"ref"`
	Branch      string          `json:"branch,omitempty"`
	SHA         string          `json:"sha,omitempty"`
	State       string          `json:"state"` // queued, waiting, running, succeeded, ...
	Reason      string          `json:"reason,omitempty"`
	RequestedBy string          `json:"requestedBy"`
	Source      string          `json:"source"` // api, push or reconcile
	Attempt     int             `json:"attempt"`
	TaskName    string          `json:"taskName,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	NotBefore   *time.Time      `json:"notBefore,omitempty"`
	FirstSeenAt *time.Time      `json:"firstSeenAt,omitempty"`
	StartedAt   *time.Time      `json:"startedAt,omitempty"`
	FinishedAt  *time.Time      `json:"finishedAt,omitempty"`
	CancelledBy string          `json:"cancelledBy,omitempty"`
	MergedIDs   []string        `json:"mergedIds,omitempty"`
	Result      json.RawMessage `json:"result,omitempty"` // the runner's result JSON
}

// Builder is a BuildKit builder's latest probe.
type Builder struct {
	Platform  string    `json:"platform"`
	Address   string    `json:"address"`
	State     string    `json:"state"`     // healthy, unreachable or refused
	Workers   int       `json:"workers"`   // 0 unless healthy
	CheckedAt time.Time `json:"checkedAt"` // when the latest probe started
	Since     time.Time `json:"since"`     // when the current state began
	Error     string    `json:"error,omitempty"`
}

// errNoQueues refuses a snapshot without its required queues (null, say).
var errNoQueues = errors.New("snapshot without queues")

// DecodeSnapshot decodes a snapshot, refusing one without queues.
func DecodeSnapshot(data []byte) (Snapshot, error) {
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, err
	}
	if snap.Queues == nil {
		return Snapshot{}, errNoQueues
	}
	return snap, nil
}
