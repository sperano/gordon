package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/sperano/gordon/internal/event"
)

// ErrNotWebCommand refuses a command the web app may not store: one
// outside event.WebCommands, a chain step, or one whose key lacks
// event.WebKeyPrefix.
var ErrNotWebCommand = errors.New("not a web app command")

// WebCommand is the inbox delivery of the web app's command c, which the
// worker routes like a /v2/ command (a create-task as a command on its
// project); it fails on a command Validate refuses or that is no web
// command. tokenID is the API token it was sent with, recorded in
// event.WebTokenHeader; 0 for a forward-authenticated caller's.
func WebCommand(c event.Command, tokenID int64) (Delivery, error) {
	if !slices.Contains(event.WebCommands, c.Name) || !strings.HasPrefix(c.Key, event.WebKeyPrefix) || c.Chain != 0 {
		return Delivery{}, ErrNotWebCommand
	}
	if err := c.Validate(); err != nil {
		return Delivery{}, err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return Delivery{}, fmt.Errorf("web command: %w", err)
	}
	headers := map[string]string{event.WebCommandHeader: string(c.Name)}
	if tokenID != 0 {
		headers[event.WebTokenHeader] = strconv.FormatInt(tokenID, 10)
	}
	return Delivery{Source: event.SourceCommand, DeliveryKey: c.DeliveryKey(), RequestKey: c.DeliveryKey(),
		Kind: c.Kind(), Headers: headers, Body: raw}, nil
}

// AcceptWebCommand stores the web app's command c, sent with the API
// token tokenID (0: none, see WebCommand), in the inbox and returns its
// delivery key; dup is a key already stored for the task (the first
// command sent with it is the one decided).
func (s *Store) AcceptWebCommand(ctx context.Context, c event.Command, tokenID int64) (key string, dup bool, err error) {
	d, err := WebCommand(c, tokenID)
	if err != nil {
		return "", false, err
	}
	var id int64
	err = s.pool.QueryRow(ctx, `INSERT INTO inbox (`+workerInboxInsert+`)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT DO NOTHING RETURNING id`,
		string(d.Source), d.DeliveryKey, d.RequestKey, string(d.Kind), d.Scope, d.Headers, d.Body).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return d.DeliveryKey, true, nil
	}
	return d.DeliveryKey, false, err
}
