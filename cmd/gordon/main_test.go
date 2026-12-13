package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestUsage(t *testing.T) {
	want := "usage: gordon receiver|worker|web|migrate|import-vikunja [flags]|import-fonderie [--write]|mcp-token <identity>"
	if usage != want {
		t.Errorf("usage = %q, want %q", usage, want)
	}
	for _, args := range [][]string{nil, {"serve"}, {"worker", "extra"}, {"mcp-token"}, {"mcp-token", "a", "b"}} {
		var out, errOut bytes.Buffer
		if code := run(context.Background(), args, func(string) string { return "" }, &out, &errOut); code != exitUsage {
			t.Errorf("run(%v) = %d, want %d", args, code, exitUsage)
		}
		if strings.TrimSpace(errOut.String()) != usage {
			t.Errorf("run(%v) printed %q", args, errOut.String())
		}
	}
}

func TestConfigErrorExitsWithItsReason(t *testing.T) {
	for _, mode := range []string{"receiver", "worker", "migrate", "import-vikunja", "import-fonderie"} {
		var out bytes.Buffer
		code := run(context.Background(), []string{mode}, func(string) string { return "" }, &out, &out)
		if code != exitFailed || !strings.Contains(out.String(), "GORDON_DATABASE_URL_FILE is required") ||
			!strings.Contains(out.String(), `"mode":"`+mode+`"`) {
			t.Errorf("%s with no configuration: exit %d, log %s", mode, code, out.String())
		}
	}
}

func TestImportVikunjaRefusesABadFlag(t *testing.T) {
	for _, args := range [][]string{{"--unrouted=drop"}, {"--write", "extra"}, {"--nope"}} {
		var out bytes.Buffer
		code := run(context.Background(), append([]string{"import-vikunja"}, args...), func(string) string { return "" }, &out, &out)
		if code != exitFailed || !strings.Contains(out.String(), `"mode":"import-vikunja"`) ||
			strings.Contains(out.String(), "GORDON_DATABASE_URL_FILE") {
			t.Errorf("import-vikunja %v: exit %d, log %s", args, code, out.String())
		}
	}
}

func TestImportFonderieRefusesABadFlag(t *testing.T) {
	for _, args := range [][]string{{"--verify"}, {"--write", "extra"}} {
		var out bytes.Buffer
		code := run(context.Background(), append([]string{"import-fonderie"}, args...), func(string) string { return "" }, &out, &out)
		if code != exitFailed || !strings.Contains(out.String(), `"mode":"import-fonderie"`) ||
			!strings.Contains(out.String(), "usage: gordon import-fonderie [--write]") ||
			strings.Contains(out.String(), "GORDON_DATABASE_URL_FILE") {
			t.Errorf("import-fonderie %v: exit %d, log %s", args, code, out.String())
		}
	}
}

func TestWebConfigErrorExitsWithItsReason(t *testing.T) {
	var out bytes.Buffer
	env := func(k string) string {
		if k == "GORDON_LOG_LEVEL" {
			return "loud"
		}
		return ""
	}
	code := run(context.Background(), []string{"web"}, env, &out, &out)
	if code != exitFailed || !strings.Contains(out.String(), `GORDON_LOG_LEVEL: log level \"loud\"`) ||
		!strings.Contains(out.String(), `"mode":"web"`) {
		t.Errorf("web with a bad log level: exit %d, log %s", code, out.String())
	}
}

func TestWebStartsAndStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	env := func(k string) string {
		return map[string]string{"GORDON_LISTEN_ADDR": "127.0.0.1:0", "GORDON_ADMIN_ADDR": "127.0.0.1:0"}[k]
	}
	var out bytes.Buffer
	if code := run(ctx, []string{"web"}, env, &out, &out); code != exitOK {
		t.Fatalf("web stopped by its context: exit %d, log %s", code, out.String())
	}
	if !strings.Contains(out.String(), `"msg":"web started"`) {
		t.Errorf("log %s, want the start line", out.String())
	}
}
