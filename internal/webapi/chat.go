package webapi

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

const (
	chatLimit   = 200
	chatTimeout = 5 * time.Second
)

type chatPage struct {
	Entries []store.GlobalChatEntry `json:"entries"`
	Next    int64                   `json:"next,omitempty"`
}

func (a *API) chat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, HEAD, POST")
		writeError(w, http.StatusMethodNotAllowed, ErrMethodNotAllowed)
		return
	}
	if a.cfg.Chat == nil || a.cfg.Routing.GlobalSession == nil {
		writeError(w, http.StatusServiceUnavailable, ErrNotConfigured)
		return
	}
	if !acquire(a.querySlots) {
		writeError(w, http.StatusServiceUnavailable, ErrBusy)
		return
	}
	defer func() { <-a.querySlots }()
	ctx, cancel := context.WithTimeout(r.Context(), chatTimeout)
	defer cancel()
	if r.Method == http.MethodPost {
		a.postChat(ctx, w, r)
		return
	}
	a.getChat(ctx, w, r)
}

func (a *API) getChat(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	after, limit, ok := webChatPageArgs(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "after must be non-negative and limit must be from 1 to 200")
		return
	}
	entries, err := a.cfg.Chat.GlobalChatEntries(ctx, after, limit)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, ErrUnavailable)
		return
	}
	page := chatPage{Entries: entries}
	if after >= 0 && len(entries) == limit {
		page.Next = entries[len(entries)-1].ID
	}
	writeChatJSON(w, http.StatusOK, page)
}

func webChatPageArgs(r *http.Request) (int64, int, bool) {
	after, limit := int64(-1), chatLimit
	var err error
	if raw := r.URL.Query().Get("after"); raw != "" {
		after, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 {
			return 0, 0, false
		}
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > chatLimit {
			return 0, 0, false
		}
	}
	return after, limit, true
}

func (a *API) postChat(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		writeError(w, http.StatusBadRequest, "the Idempotency-Key header is required")
		return
	}
	if strings.HasPrefix(key, event.AgentKeyPrefix) || strings.HasPrefix(key, event.SyntheticKeyPrefix) ||
		strings.HasPrefix(key, event.WebKeyPrefix) {
		writeError(w, http.StatusBadRequest, "reserved idempotency key prefix")
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*event.MaxAskText))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	c := event.Command{Key: event.WebKeyPrefix + key, Name: event.CommandChat, Text: body.Text}
	if err := c.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), event.ErrMalformed.Error()+": "))
		return
	}
	delivery, dup, err := a.cfg.Chat.AcceptWebCommand(ctx, c, 0)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, ErrUnavailable)
		return
	}
	writeChatJSON(w, http.StatusAccepted, map[string]any{"delivery_key": delivery, "duplicate": dup})
}

func writeChatJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body) //nolint:errcheck
}
