package usage

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"
)

const codexLogin = `{"tokens":{"access_token":"acc","account_id":"acct-1"}}`

func codexAnswer(body string) *fakeProvider {
	return &fakeProvider{status: http.StatusOK, body: body}
}

func TestCodexProbeRequest(t *testing.T) {
	f := codexAnswer(`{"rate_limit":{"primary_window":{"used_percent":3}}}`)
	p := &Prober{HTTP: &http.Client{Transport: f}, CodexURL: "http://codex.test/usage"}
	if _, err := p.codex(context.Background(), codexLogin, testNow); err != nil {
		t.Fatal(err)
	}
	req := f.requests[0]
	if req.Method != http.MethodGet || req.URL.String() != "http://codex.test/usage" {
		t.Fatalf("request %s %s", req.Method, req.URL)
	}
	for k, want := range map[string]string{"Authorization": "Bearer acc", "ChatGPT-Account-Id": "acct-1",
		"User-Agent": "gordon"} {
		if got := req.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if _, err := p.codex(context.Background(), `{"tokens":{"access_token":"acc"}}`, testNow); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.requests[1].Header["Chatgpt-Account-Id"]; ok {
		t.Fatal("a login without an account id sent ChatGPT-Account-Id")
	}
}

func TestCodexProbeReadsBothWindows(t *testing.T) {
	resetAt := testNow.Add(3 * 24 * time.Hour)
	f := codexAnswer(`{"plan_type":"plus","rate_limit":{"limit_reached":false,
		"primary_window":{"used_percent":81.5,"limit_window_seconds":18000,"reset_after_seconds":3600},
		"secondary_window":{"used_percent":20,"limit_window_seconds":604800,"reset_at":` + unix(resetAt) + `}}}`)
	p := &Prober{HTTP: &http.Client{Transport: f}}
	got, err := p.codex(context.Background(), codexLogin, testNow)
	want := Report{State: Warning, Plan: "plus", Windows: []Window{
		{Type: WindowFiveHour, UsedPercent: 81.5, ResetsAt: testNow.Add(time.Hour)},
		{Type: WindowWeekly, UsedPercent: 20, ResetsAt: resetAt}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("codex = %+v, %v, want %+v", got, err, want)
	}
}

func TestCodexReport(t *testing.T) {
	for _, c := range []struct {
		name    string
		answer  codexUsage
		want    Report
		wantErr string
	}{
		{"limit reached, another span, no reset", codexUsage{RateLimit: &codexRateLimit{LimitReached: true,
			SecondaryWindow: &codexWindow{UsedPercent: 100, LimitWindowSeconds: 3600}}},
			Report{State: Limited, Windows: []Window{{UsedPercent: 100}}}, ""},
		{"no rate limit", codexUsage{PlanType: "pro"}, Report{}, "the answer has no rate limits"},
		{"no window", codexUsage{RateLimit: &codexRateLimit{}}, Report{}, "the answer has no rate limits"},
	} {
		got, err := codexReport(c.answer, testNow)
		if c.wantErr != "" {
			if err == nil || err.Error() != c.wantErr {
				t.Errorf("%s: error %v, want %q", c.name, err, c.wantErr)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: codexReport = %+v, %v, want %+v", c.name, got, err, c.want)
		}
	}
}

func TestCodexProbeFailures(t *testing.T) {
	for _, c := range []struct {
		name, login string
		f           *fakeProvider
		wantErr     string
	}{
		{"an auth.json that is not JSON", "{", codexAnswer("{}"),
			"codex: decoding the auth.json: unexpected end of JSON input"},
		{"an API key login", `{"OPENAI_API_KEY":"sk"}`, codexAnswer("{}"),
			"codex: the auth.json has no ChatGPT access token"},
		{"an expired token", codexLogin, &fakeProvider{status: http.StatusUnauthorized},
			"codex: HTTP Unauthorized"},
		{"an answer that is not JSON", codexLogin, codexAnswer("<html>"),
			"codex: decoding the answer: invalid character '<' looking for beginning of value"},
		{"an answer without limits", codexLogin, codexAnswer(`{"plan_type":"plus"}`),
			"codex: the answer has no rate limits"},
	} {
		p := &Prober{HTTP: &http.Client{Transport: c.f}}
		_, err := p.codex(context.Background(), c.login, testNow)
		if err == nil || err.Error() != c.wantErr {
			t.Errorf("%s: error %v, want %q", c.name, err, c.wantErr)
		}
	}
}
