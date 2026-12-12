package apiv2

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/store"
)

const PathChat = Prefix + "chat"

const (
	defaultChatLimit = 200
	maxChatLimit     = 200
	maxChatRequests  = 4
	chatTimeout      = 5 * time.Second
)

type ChatStore interface {
	GlobalChatEntries(ctx context.Context, after int64, limit int) ([]store.GlobalChatEntry, error)
	Accept(ctx context.Context, d store.Delivery) (int64, bool, error)
}

type ChatConfig struct {
	Store   ChatStore
	Enabled bool
}

func (a *API) WithChat(c ChatConfig) *API { a.chat = &c; return a }

type ChatPage struct {
	Entries []store.GlobalChatEntry `json:"entries"`
	Next    int64                   `json:"next,omitempty"`
}

type ChatAccepted struct {
	Command     event.CommandName `json:"command,omitempty"`
	DeliveryKey string            `json:"delivery_key"`
	Duplicate   bool              `json:"duplicate"`
}

func (a *API) chatRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, HEAD, POST")
		writeJSON(w, http.StatusMethodNotAllowed, Error{Error: ErrMethodNotAllowed})
		return
	}
	if a.chat == nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: "chat API not configured"})
		return
	}
	if !a.chat.Enabled {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: "global chat is not configured"})
		return
	}
	select {
	case a.chatSlots <- struct{}{}:
		defer func() { <-a.chatSlots }()
	default:
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonBusy})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), chatTimeout)
	defer cancel()
	if r.Method == http.MethodPost {
		a.postChat(ctx, w, r)
		return
	}
	a.getChat(ctx, w, r)
}

func (a *API) getChat(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	after, limit, ok := chatPageArgs(r)
	if !ok {
		writeJSON(w, http.StatusBadRequest, Error{Error: "after must be non-negative and limit must be from 1 to 200"})
		return
	}
	entries, err := a.chat.Store.GlobalChatEntries(ctx, after, limit)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonDatabase})
		return
	}
	page := ChatPage{Entries: entries}
	if after >= 0 && len(entries) == limit {
		page.Next = entries[len(entries)-1].ID
	}
	writeJSON(w, http.StatusOK, page)
}

func chatPageArgs(r *http.Request) (int64, int, bool) {
	after, limit := int64(-1), defaultChatLimit
	var err error
	if raw := r.URL.Query().Get("after"); raw != "" {
		after, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 {
			return 0, 0, false
		}
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > maxChatLimit {
			return 0, 0, false
		}
	}
	return after, limit, true
}

func (a *API) postChat(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get(IdempotencyKeyHeader)
	if key == "" {
		writeJSON(w, http.StatusBadRequest, Error{Error: ErrNoIdempotencyKey})
		return
	}
	if strings.HasPrefix(key, event.AgentKeyPrefix) || strings.HasPrefix(key, event.SyntheticKeyPrefix) ||
		strings.HasPrefix(key, event.WebKeyPrefix) {
		writeJSON(w, http.StatusBadRequest, Error{Error: "reserved idempotency key prefix"})
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if status, err := decodeBody(w, r, maxCommandBody, &body); err != nil {
		writeJSON(w, status, Error{Error: err.Error()})
		return
	}
	c := event.Command{Key: key, Name: event.CommandChat, Text: body.Text}
	if err := c.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, Error{Error: strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": ")})
		return
	}
	raw, err := json.Marshal(c)
	if err != nil {
		panic(err)
	}
	d := store.Delivery{Source: event.SourceCommand, DeliveryKey: c.DeliveryKey(), RequestKey: c.DeliveryKey(),
		Kind: event.CommandGlobal, Headers: map[string]string{}, Body: raw}
	_, dup, err := a.chat.Store.Accept(ctx, d)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, Error{Error: ReasonDatabase})
		return
	}
	answer := ChatAccepted{Command: event.CommandChat, DeliveryKey: d.DeliveryKey, Duplicate: dup}
	if dup {
		answer.Command = ""
	}
	writeJSON(w, http.StatusAccepted, answer)
}
