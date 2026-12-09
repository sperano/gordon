package usage

import (
	"context"
	"net/http"
	"reflect"
	"strconv"
	"testing"
	"time"
)

// claudeHeaders are the unified rate-limit headers of an answer; "" leaves
// one out.
func claudeHeaders(status, used5h, used7d string) http.Header {
	h := http.Header{}
	for k, v := range map[string]string{"status": status, "5h-utilization": used5h, "7d-utilization": used7d} {
		if v != "" {
			h.Set("anthropic-ratelimit-unified-"+k, v)
		}
	}
	return h
}

func unix(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }

func TestParseClaudeLimits(t *testing.T) {
	reset5h, reset7d := testNow.Add(2*time.Hour), testNow.Add(72*time.Hour)
	withResets := claudeHeaders("allowed", "0.12", "0.34")
	withResets.Set("anthropic-ratelimit-unified-5h-reset", unix(reset5h))
	withResets.Set("anthropic-ratelimit-unified-7d-reset", unix(reset7d))
	badReset := claudeHeaders("allowed", "0.1", "")
	badReset.Set("anthropic-ratelimit-unified-5h-reset", "soon")
	for _, c := range []struct {
		name    string
		h       http.Header
		want    Report
		wantErr string
	}{
		{"both windows with their resets", withResets, Report{State: OK, Windows: []Window{
			{Type: WindowFiveHour, UsedPercent: 12, ResetsAt: reset5h},
			{Type: WindowWeekly, UsedPercent: 34, ResetsAt: reset7d}}}, ""},
		{"warning from the status", claudeHeaders("allowed_warning", "0.5", ""),
			Report{State: Warning, Windows: []Window{{Type: WindowFiveHour, UsedPercent: 50}}}, ""},
		{"warning from a window at the threshold", claudeHeaders("allowed", "", "0.8"),
			Report{State: Warning, Windows: []Window{{Type: WindowWeekly, UsedPercent: 80}}}, ""},
		{"limited", claudeHeaders("rejected", "1", "0.2"), Report{State: Limited, Windows: []Window{
			{Type: WindowFiveHour, UsedPercent: 100}, {Type: WindowWeekly, UsedPercent: 20}}}, ""},
		{"a status alone", claudeHeaders("allowed", "", ""), Report{State: OK, Windows: []Window{}}, ""},
		{"no header", http.Header{}, Report{}, "the answer has no rate limits"},
		{"a bad utilization", claudeHeaders("allowed", "lots", ""), Report{},
			`5h utilization "lots": strconv.ParseFloat: parsing "lots": invalid syntax`},
		{"a bad reset", badReset, Report{},
			`5h reset "soon": strconv.ParseInt: parsing "soon": invalid syntax`},
	} {
		got, err := parseClaudeLimits(c.h)
		if c.wantErr != "" {
			if err == nil || err.Error() != c.wantErr {
				t.Errorf("%s: error %v, want %q", c.name, err, c.wantErr)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: parseClaudeLimits = %+v, %v, want %+v", c.name, got, err, c.want)
		}
	}
}

func TestClaudeProbeRequest(t *testing.T) {
	f := claudeOK()
	p := &Prober{HTTP: &http.Client{Transport: f}, ClaudeURL: "http://claude.test/v1/messages"}
	if _, err := p.claude(context.Background(), "tok"); err != nil {
		t.Fatal(err)
	}
	req := f.requests[0]
	if req.Method != http.MethodPost || req.URL.String() != "http://claude.test/v1/messages" {
		t.Fatalf("request %s %s", req.Method, req.URL)
	}
	for k, want := range map[string]string{"Authorization": "Bearer tok", "Anthropic-Version": "2023-06-01",
		"Anthropic-Beta": "oauth-2025-04-20", "Content-Type": "application/json"} {
		if got := req.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	want := `{"model":"claude-haiku-5-5","max_tokens":1,"system":"You are Claude Code, Anthropic's official CLI for Claude.","messages":[{"role":"user","content":"ok"}]}`
	if f.bodies[0] != want {
		t.Fatalf("body %s, want %s", f.bodies[0], want)
	}
}

func TestClaudeProbeAnswers(t *testing.T) {
	limited := claudeOK()
	limited.status = http.StatusTooManyRequests
	limited.header.Set("anthropic-ratelimit-unified-status", "rejected")
	for _, c := range []struct {
		name      string
		f         *fakeProvider
		wantState State
		wantErr   string
	}{
		{"a rejected request still tells", limited, Limited, ""},
		{"a server error", &fakeProvider{status: http.StatusInternalServerError, header: claudeOK().header},
			"", "claude: HTTP Internal Server Error"},
		{"an answer without the headers", &fakeProvider{status: http.StatusOK}, "",
			"claude: the answer has no rate limits"},
	} {
		p := &Prober{HTTP: &http.Client{Transport: c.f}}
		got, err := p.claude(context.Background(), "tok")
		if c.wantErr != "" {
			if err == nil || err.Error() != c.wantErr {
				t.Errorf("%s: error %v, want %q", c.name, err, c.wantErr)
			}
			continue
		}
		if err != nil || got.State != c.wantState {
			t.Errorf("%s: %+v, %v, want %s", c.name, got, err, c.wantState)
		}
	}
}
