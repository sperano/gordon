package usage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// codexUsageURL is the ChatGPT backend Codex reads its rate limits from.
// It takes the login's access token, which the Kelos controller's
// refresher keeps fresh in the Secret.
const codexUsageURL = "https://chatgpt.com/backend-api/wham/usage"

const (
	codexAccountHeader = "ChatGPT-Account-Id"
	codexUserAgent     = "gordon"
	// maxCodexAnswerBytes bounds the usage answer decoded.
	maxCodexAnswerBytes = 1 << 20
)

// errNoCodexLogin is an auth.json without a ChatGPT login (an API key).
var errNoCodexLogin = errors.New("codex: the auth.json has no ChatGPT access token")

// codexAuth is the part of ~/.codex/auth.json the probe reads.
type codexAuth struct {
	Tokens struct {
		AccessToken string `json:"access_token"`
		AccountID   string `json:"account_id"`
	} `json:"tokens"`
}

// codexUsage is the part of the usage answer the probe reads.
type codexUsage struct {
	PlanType  string          `json:"plan_type"`
	RateLimit *codexRateLimit `json:"rate_limit"`
}

// codexRateLimit is the short (primary) and weekly (secondary) window.
type codexRateLimit struct {
	LimitReached    bool         `json:"limit_reached"`
	PrimaryWindow   *codexWindow `json:"primary_window"`
	SecondaryWindow *codexWindow `json:"secondary_window"`
}

type codexWindow struct {
	UsedPercent        float64 `json:"used_percent"`
	LimitWindowSeconds int64   `json:"limit_window_seconds"`
	ResetAfterSeconds  int64   `json:"reset_after_seconds"`
	ResetAt            int64   `json:"reset_at"`
}

// codex asks for the rate limits of the login in authJSON.
func (p *Prober) codex(ctx context.Context, authJSON string, now time.Time) (Report, error) {
	var auth codexAuth
	if err := json.Unmarshal([]byte(authJSON), &auth); err != nil {
		return Report{}, fmt.Errorf("codex: decoding the auth.json: %w", err)
	}
	if auth.Tokens.AccessToken == "" {
		return Report{}, errNoCodexLogin
	}
	endpoint := p.CodexURL
	if endpoint == "" {
		endpoint = codexUsageURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Report{}, fmt.Errorf("codex: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+auth.Tokens.AccessToken)
	if auth.Tokens.AccountID != "" {
		req.Header.Set(codexAccountHeader, auth.Tokens.AccountID)
	}
	req.Header.Set("User-Agent", codexUserAgent)
	resp, err := p.client().Do(req)
	if err != nil {
		return Report{}, fmt.Errorf("codex: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBytes))
		return Report{}, fmt.Errorf("codex: HTTP %s", resp.Status)
	}
	var answer codexUsage
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxCodexAnswerBytes)).Decode(&answer); err != nil {
		return Report{}, fmt.Errorf("codex: decoding the answer: %w", err)
	}
	r, err := codexReport(answer, now)
	if err != nil {
		return Report{}, fmt.Errorf("codex: %w", err)
	}
	return r, nil
}

// codexReport reads the primary (short) then secondary (weekly) windows.
func codexReport(answer codexUsage, now time.Time) (Report, error) {
	limits := answer.RateLimit
	if limits == nil || (limits.PrimaryWindow == nil && limits.SecondaryWindow == nil) {
		return Report{}, errNoLimits
	}
	windows := []Window{}
	for _, w := range []*codexWindow{limits.PrimaryWindow, limits.SecondaryWindow} {
		if w != nil {
			windows = append(windows, w.window(now))
		}
	}
	return Report{State: stateOf(limits.LimitReached, false, windows), Plan: answer.PlanType,
		Windows: windows}, nil
}

// window is w in Gordon's terms: its reset is reset_at, else now plus
// reset_after_seconds, else unknown.
func (w codexWindow) window(now time.Time) Window {
	out := Window{Type: windowType(time.Duration(w.LimitWindowSeconds) * time.Second), UsedPercent: w.UsedPercent}
	switch {
	case w.ResetAt > 0:
		out.ResetsAt = time.Unix(w.ResetAt, 0).UTC()
	case w.ResetAfterSeconds > 0:
		out.ResetsAt = now.Add(time.Duration(w.ResetAfterSeconds) * time.Second).UTC()
	}
	return out
}
