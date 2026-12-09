package fonderie

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// CancelOutcome is fonderie's answer to a cancel: one per status it
// documents for DELETE /api/v1/builds/{id}.
type CancelOutcome int

// The cancel answers fonderie documents.
const (
	// Cancelled is a 200: the build is cancelled (Build is its new state).
	Cancelled CancelOutcome = iota + 1
	// Invalid is a 400: Problems lists what fonderie refused (a bad
	// actor).
	Invalid
	// NotFound is a 404: no build has that id.
	NotFound
	// NotCancellable is a 409: the build has finished (State is its state).
	NotCancellable
)

// CancelResult is a cancel's answer: its outcome, and the fields of it
// fonderie sent.
type CancelResult struct {
	Outcome CancelOutcome
	// Build is the cancelled build, for Cancelled.
	Build *Build
	// Message is fonderie's error field, for NotFound and NotCancellable
	// (and Invalid when it lists no problems).
	Message string
	// Problems are fonderie's refusals, for Invalid.
	Problems []string
	// State is the finished build's state, for NotCancellable.
	State string
}

// refusal is the body of a 400, 404 or 409.
type refusal struct {
	Error    string   `json:"error"`
	Problems []string `json:"problems"`
	State    string   `json:"state"`
}

// refusals maps the refusals fonderie documents to their outcome.
var refusals = map[int]CancelOutcome{
	http.StatusBadRequest: Invalid,
	http.StatusNotFound:   NotFound,
	http.StatusConflict:   NotCancellable,
}

// Cancel cancels build id as actor (no actor header when empty). Each
// answer fonderie documents is a CancelResult; any other (a wrong token,
// a 5xx, no answer, a body that does not decode) is an error wrapping
// ErrUnavailable.
func (c *Client) Cancel(ctx context.Context, id, actor string) (CancelResult, error) {
	var header http.Header
	if actor != "" {
		header = http.Header{ActorHeader: {actor}}
	}
	status, body, err := c.call(ctx, http.MethodDelete, buildsPath+url.PathEscape(id), header)
	if err != nil {
		return CancelResult{}, unavailable(err)
	}
	if status == http.StatusOK {
		var b Build
		if err := json.Unmarshal(body, &b); err != nil {
			return CancelResult{}, unavailable(fmt.Errorf("fonderie: the cancelled build: %w", err))
		}
		return CancelResult{Outcome: Cancelled, Build: &b}, nil
	}
	outcome, ok := refusals[status]
	if !ok {
		return CancelResult{}, unavailable(newError(status, body))
	}
	var r refusal
	if err := json.Unmarshal(body, &r); err != nil {
		return CancelResult{}, unavailable(fmt.Errorf("fonderie: a %d answer: %w", status, err))
	}
	return CancelResult{Outcome: outcome, Message: r.Error, Problems: r.Problems, State: r.State}, nil
}
