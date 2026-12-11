// Package usage asks the providers how much of each subscription
// account's limit windows is used: Vigie's usage probe, folded in. The
// runs' results (internal/limits) tell a limit only once a run stopped on
// it; the probe tells the share used before that, and the plan.
//
// It reads each account's token from a file the deployment mounts,
// <Dir>/<credential Secret>/<key> (CLAUDE_CODE_OAUTH_TOKEN for a Claude
// account, CODEX_AUTH_JSON for a Codex one), on every probe: the Secrets
// rotate, and `just kelos-claude-use` swaps the active Claude copy. A
// missing file turns the account's probe off. A sibling copy
// <credential>-<account> holding the same token names the account in use. Gordon never refreshes a
// token: that would rotate the Codex refresh token from under the agents.
package usage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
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
	// Account names the account whose copy beside the credential holds
	// the same token (primary for claude-oauth-primary), "" for none or
	// several. Matched on every read, never cached: a copy may change while
	// the credential's token does not.
	Account string
}

// Prober reads the accounts' usage, reusing a reading younger than Every
// of the same token. Its zero URLs are the providers'. Safe for
// concurrent use: concurrent reads of a stale account's token share one
// probe, a changed token is probed at once (beside the old token's probe
// still under way, whose reading is dropped), and an account's probe
// never holds up another account's read.
type Prober struct {
	Dir   string
	Every time.Duration
	HTTP  *http.Client
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// ClaudeURL and CodexURL replace the providers' endpoints in tests.
	ClaudeURL, CodexURL string

	mu       sync.Mutex
	cache    map[string]cached // by credential
	inflight map[string]*call  // by credential
}

// cached is a reading and the hash of the token it was made with.
type cached struct {
	token  [sha256.Size]byte
	report Report
}

// call is a probe under way: report is set once done is closed.
// waiters counts the reads that started or joined it, under p.mu.
type call struct {
	token   [sha256.Size]byte
	done    chan struct{}
	report  Report
	waiters int
}

// errNoLimits is a provider answer that carries no limit window.
var errNoLimits = errors.New("the answer has no rate limits")

// Read is credential's reading, nil when its runner has no probe or its
// token file does not exist. It never fails: a failure is a Failed
// report. When ctx ends before the probe answers, Read answers a Failed
// report of ctx's error; the probe goes on (it is shared by the reads
// waiting on it), bounded by Timeout, and its reading is kept.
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
	sum := sha256.Sum256([]byte(token))
	account := p.account(credential, key, sum)
	r, c, started := p.join(credential, sum, now)
	if r != nil {
		r.Account = account
		return r
	}
	if started {
		go p.run(c, credential, runner, token, now)
	}
	select {
	case <-c.done:
	case <-ctx.Done():
		select {
		case <-c.done:
		default:
			return &Report{State: Failed, ReadAt: now, Err: ctx.Err(), Account: account}
		}
	}
	out := c.report
	out.Account = account
	return &out
}

// join is credential's fresh cached reading of sum, else the probe of
// sum under way, joined, else a new probe of sum registered (started
// true) for the caller to run: all under one lock, so concurrent reads
// of sum never start two probes. A probe of the credential's other
// token already under way is left to finish uncached.
func (p *Prober) join(credential string, sum [sha256.Size]byte, now time.Time) (*Report, *call, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.cache[credential]; ok && c.token == sum && now.Sub(c.report.ReadAt) < p.Every {
		r := c.report
		return &r, nil, false
	}
	if c, ok := p.inflight[credential]; ok && c.token == sum {
		c.waiters++
		return nil, c, false
	}
	c := &call{token: sum, done: make(chan struct{}), waiters: 1}
	if p.inflight == nil {
		p.inflight = map[string]*call{}
	}
	p.inflight[credential] = c
	return nil, c, true
}

// run probes c's token, caches the reading unless another token's probe
// replaced c meanwhile, and ends c.
func (p *Prober) run(c *call, credential, runner, token string, now time.Time) {
	c.report = p.probe(context.Background(), runner, token, now)
	p.mu.Lock()
	if p.inflight[credential] == c {
		delete(p.inflight, credential)
		if p.cache == nil {
			p.cache = map[string]cached{}
		}
		p.cache[credential] = cached{token: c.token, report: c.report}
	}
	p.mu.Unlock()
	close(c.done)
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
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) && !errors.Is(err, fs.ErrNotExist) {
		// Not the path: it would show the API's callers the mount.
		return "", fmt.Errorf("%s/%s: %w", credential, key, pathErr.Err)
	}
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
