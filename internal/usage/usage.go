// Package usage asks the providers how much of each subscription
// account's limit windows is used: Vigie's usage probe, folded in. The
// runs' results (internal/limits) tell a limit only once a run stopped on
// it; the probe tells the share used before that, and the plan.
//
// It reads each account's token from a file the deployment mounts,
// <Dir>/<credential Secret>/<key> (CLAUDE_CODE_OAUTH_TOKEN for a Claude
// account, CODEX_AUTH_JSON for a Codex one), on every probe: the Secrets
// rotate, and `just kelos-claude-use` swaps the active Claude copy. A
// missing file turns the account's probe off. Gordon never refreshes a
// token: that would rotate the Codex refresh token from under the agents.
package usage

import (
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The runner types whose accounts the probe reads.
const (
	RunnerClaude = "claude-code"
	RunnerCodex  = "codex"
)

// The Secret keys holding the tokens, as the Kelos chart stores them.
const (
	// ClaudeTokenKey holds a `claude setup-token` token.
	ClaudeTokenKey = "CLAUDE_CODE_OAUTH_TOKEN"
	// CodexAuthKey holds the Codex login, ~/.codex/auth.json.
	CodexAuthKey = "CODEX_AUTH_JSON"
)

// DefaultEvery is how long a reading is reused: a Claude probe is a
// Messages request, so the header's polls must not each make one.
const DefaultEvery = 5 * time.Minute

// Timeout bounds one probe, the provider's answer read included.
const Timeout = 10 * time.Second

// WarnPercent is the share of a window used from which an account shows
// as WARNING when its provider does not say so itself.
const WarnPercent = 80

// The window types, named as the agent image's limit-type output names
// them (internal/limits), so the page labels both alike.
const (
	WindowFiveHour = "five_hour"
	WindowWeekly   = "weekly"
)

// The window spans the types stand for.
const (
	fiveHours = 5 * time.Hour
	week      = 7 * 24 * time.Hour
)

// State is what the provider said of the account.
type State string

// The states, as the web API's UsageState names them.
const (
	OK      State = "OK"
	Warning State = "WARNING"
	Limited State = "LIMITED"
	// Failed: the token could not be read or the provider not asked.
	Failed State = "ERROR"
)

// Window is one limit window of an account.
type Window struct {
	// Type is WindowFiveHour or WindowWeekly, "" for another span.
	Type        string
	UsedPercent float64
	// ResetsAt is zero when the provider gave no reset.
	ResetsAt time.Time
}

// Report is one reading of an account.
type Report struct {
	State State
	// Plan is the subscription plan the provider named, "" for none.
	Plan    string
	Windows []Window
	ReadAt  time.Time
	// Err is why the reading failed (State Failed), nil otherwise.
	Err error
}

// Prober reads the accounts' usage, reusing a reading younger than Every
// of the same token. Its zero URLs are the providers'. Safe for
// concurrent use: one probe runs at a time, so concurrent reads of a
// stale account make one request.
type Prober struct {
	Dir   string
	Every time.Duration
	HTTP  *http.Client
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// ClaudeURL and CodexURL replace the providers' endpoints in tests.
	ClaudeURL, CodexURL string

	mu    sync.Mutex
	cache map[string]cached // by credential
}

// cached is a reading and the hash of the token it was made with.
type cached struct {
	token  [sha256.Size]byte
	report Report
}

// errNoLimits is a provider answer that carries no limit window.
var errNoLimits = errors.New("the answer has no rate limits")

// Read is credential's reading, nil when its runner has no probe or its
// token file does not exist. It never fails: a failure is a Failed
// report. ctx's cancellation does not cut a probe short (it is shared by
// the reads waiting on it), Timeout does.
func (p *Prober) Read(ctx context.Context, credential, runner string) *Report {
	key := tokenKey(runner)
	if key == "" {
		return nil
	}
	now := p.now()
	token, err := p.token(credential, key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return &Report{State: Failed, ReadAt: now, Err: err}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	sum := sha256.Sum256([]byte(token))
	if c, ok := p.cache[credential]; ok && c.token == sum && now.Sub(c.report.ReadAt) < p.Every {
		return &c.report
	}
	r := p.probe(context.WithoutCancel(ctx), runner, token, now)
	if p.cache == nil {
		p.cache = map[string]cached{}
	}
	p.cache[credential] = cached{token: sum, report: r}
	return &r
}

// probe asks runner's provider about token.
func (p *Prober) probe(ctx context.Context, runner, token string, now time.Time) Report {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	var r Report
	var err error
	if runner == RunnerCodex {
		r, err = p.codex(ctx, token, now)
	} else {
		r, err = p.claude(ctx, token)
	}
	if err != nil {
		r = Report{State: Failed, Err: err}
	}
	r.ReadAt = now
	return r
}

// token reads credential's key file, trimmed of surrounding space.
func (p *Prober) token(credential, key string) (string, error) {
	if credential == "" || credential != filepath.Base(credential) || strings.HasPrefix(credential, ".") {
		return "", fs.ErrNotExist
	}
	b, err := os.ReadFile(filepath.Join(p.Dir, credential, key))
	if err != nil {
		return "", err
	}
	t := strings.TrimSpace(string(b))
	if t == "" {
		return "", errors.New(credential + "/" + key + " is empty")
	}
	return t, nil
}

func (p *Prober) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Prober) client() *http.Client {
	if p.HTTP != nil {
		return p.HTTP
	}
	return http.DefaultClient
}

// tokenKey is the Secret key holding runner's token, "" for a runner
// with no probe.
func tokenKey(runner string) string {
	switch runner {
	case RunnerClaude:
		return ClaudeTokenKey
	case RunnerCodex:
		return CodexAuthKey
	}
	return ""
}

// windowType names a window by its span: "" for a span neither type has.
func windowType(span time.Duration) string {
	switch span {
	case fiveHours:
		return WindowFiveHour
	case week:
		return WindowWeekly
	}
	return ""
}

// stateOf is Limited when limited, else Warning when warned or when a
// window's use is at or above WarnPercent, else OK.
func stateOf(limited, warned bool, windows []Window) State {
	switch {
	case limited:
		return Limited
	case warned:
		return Warning
	}
	for _, w := range windows {
		if w.UsedPercent >= WarnPercent {
			return Warning
		}
	}
	return OK
}
