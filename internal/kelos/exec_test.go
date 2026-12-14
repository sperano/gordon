package kelos_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/coder/websocket"

	"github.com/sperano/gordon/internal/kelos"
)

// execServer runs script on each exec connection, speaking protocol.
func execServer(t *testing.T, protocol string, script func(ctx context.Context, c *websocket.Conn)) (*kelos.Client, *[]*http.Request) {
	t.Helper()
	var got []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r)
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{protocol}})
		if err != nil {
			t.Error(err)
			return
		}
		script(r.Context(), c)
	}))
	t.Cleanup(srv.Close)
	return &kelos.Client{BaseURL: srv.URL, Namespace: ns, HTTP: srv.Client()}, &got
}

// expectFrame reads one message and checks it is want.
func expectFrame(ctx context.Context, t *testing.T, c *websocket.Conn, want []byte) {
	t.Helper()
	_, msg, err := c.Read(ctx)
	if err != nil || !bytes.Equal(msg, want) {
		t.Errorf("frame %q, %v; want %q", msg, err, want)
	}
}

func write(ctx context.Context, t *testing.T, c *websocket.Conn, msg []byte) {
	t.Helper()
	if err := c.Write(ctx, websocket.MessageBinary, msg); err != nil {
		t.Error(err)
	}
}

// TestExec: stdin goes out on channel 0, stdout comes back without its
// channel byte, stderr is dropped, stdin closes on v5, and a Success
// status ends the stream.
func TestExec(t *testing.T) {
	c, got := execServer(t, kelos.ExecProtocolV5, func(ctx context.Context, conn *websocket.Conn) {
		expectFrame(ctx, t, conn, []byte("\x00hi\n"))
		write(ctx, t, conn, []byte("\x02noise"))
		write(ctx, t, conn, []byte("\x01out\n"))
		expectFrame(ctx, t, conn, []byte{255, 0})
		write(ctx, t, conn, append([]byte{3}, `{"status":"Success"}`...))
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})
	s, err := c.Exec(context.Background(), "ask-gordon-0", "kelos-agent", []string{"/kelos/bin/kelos-session-runtime", "client"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close() //nolint:errcheck // the test is over
	if _, err := s.Write([]byte("hi\n")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 3)
	if n, err := io.ReadFull(s, buf); err != nil || string(buf[:n]) != "out" {
		t.Fatalf("read %q, %v", buf[:n], err)
	}
	if err := s.CloseStdin(); err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(s)
	if err != nil || string(rest) != "\n" {
		t.Fatalf("rest %q, %v; want the newline then EOF", rest, err)
	}
	if len(*got) != 1 {
		t.Fatalf("%d connections", len(*got))
	}
	r := (*got)[0]
	wantQuery := url.Values{"container": {"kelos-agent"}, "stdin": {"true"}, "stdout": {"true"}, "stderr": {"true"},
		"command": {"/kelos/bin/kelos-session-runtime", "client"}}
	if r.URL.Path != "/api/v1/namespaces/kelos-agents/pods/ask-gordon-0/exec" || r.URL.Query().Encode() != wantQuery.Encode() {
		t.Errorf("request %s ? %s", r.URL.Path, r.URL.RawQuery)
	}
}

// TestExecFailure: a failure status ends the stream with its message.
func TestExecFailure(t *testing.T) {
	c, _ := execServer(t, kelos.ExecProtocolV5, func(ctx context.Context, conn *websocket.Conn) {
		write(ctx, t, conn, append([]byte{3}, `{"status":"Failure","message":"command terminated with exit code 1"}`...))
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})
	s, err := c.Exec(context.Background(), "p", "kelos-agent", []string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close() //nolint:errcheck // the test is over
	_, err = io.ReadAll(s)
	var ee *kelos.ExecError
	if !errors.As(err, &ee) || ee.Message != "command terminated with exit code 1" {
		t.Fatalf("err %v, want the failure's message", err)
	}
}

// TestExecV4CannotCloseStdin: a v4 stream sends no close frame.
func TestExecV4CannotCloseStdin(t *testing.T) {
	c, _ := execServer(t, kelos.ExecProtocolV4, func(ctx context.Context, conn *websocket.Conn) {
		expectFrame(ctx, t, conn, []byte("\x00x"))
		write(ctx, t, conn, append([]byte{3}, `{"status":"Success"}`...))
		_ = conn.Close(websocket.StatusNormalClosure, "")
	})
	s, err := c.Exec(context.Background(), "p", "kelos-agent", []string{"x"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close() //nolint:errcheck // the test is over
	if err := s.CloseStdin(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if rest, err := io.ReadAll(s); err != nil || len(rest) != 0 {
		t.Fatalf("rest %q, %v", rest, err)
	}
}

// TestExecRefused: a handshake the API server refuses is an Error with
// its status, observed as exec.
func TestExecRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	o := &observed{}
	c := &kelos.Client{BaseURL: srv.URL, Namespace: ns, HTTP: srv.Client(), Observe: o.observe}
	_, err := c.Exec(context.Background(), "p", "kelos-agent", []string{"x"})
	var e *kelos.Error
	if !errors.As(err, &e) || e.Op != "exec" || e.Status != http.StatusForbidden || !e.Sent || !kelos.IsRefused(err) {
		t.Fatalf("err %v, want a refused exec", err)
	}
	if o.list() != "exec=refused" {
		t.Errorf("observed %s", o.list())
	}
}

// TestExecUnreachable: an API server that cannot be reached never got
// the exec: the failure is not sent, so not ambiguous.
func TestExecUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c := &kelos.Client{BaseURL: srv.URL, Namespace: ns, HTTP: &http.Client{}}
	_, err := c.Exec(context.Background(), "p", "kelos-agent", []string{"x"})
	var e *kelos.Error
	if !errors.As(err, &e) || e.Op != "exec" || e.Sent || e.Status != 0 || kelos.IsAmbiguous(err) {
		t.Fatalf("err %v, want an exec not sent", err)
	}
}

// TestRun: the command's stdin is closed, its output dropped, and its
// status is the outcome.
func TestRun(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		want         string
	}{
		{"success", `{"status":"Success"}`, ""},
		{"failure", `{"status":"Failure","message":"command terminated with non-zero exit code: exit status 2"}`,
			"exec: command terminated with non-zero exit code: exit status 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, got := execServer(t, kelos.ExecProtocolV5, func(ctx context.Context, conn *websocket.Conn) {
				expectFrame(ctx, t, conn, []byte{255, 0})
				write(ctx, t, conn, []byte("\x01pulled\n"))
				write(ctx, t, conn, append([]byte{3}, tc.status...))
				_ = conn.Close(websocket.StatusNormalClosure, "")
			})
			err := c.Run(context.Background(), "global-chat-0", "kelos-agent", []string{"refresh", "--all"})
			if (tc.want == "" && err != nil) || (tc.want != "" && (err == nil || err.Error() != tc.want)) {
				t.Fatalf("Run = %v, want %q", err, tc.want)
			}
			var e *kelos.ExecError
			if tc.want != "" && !errors.As(err, &e) {
				t.Fatalf("Run = %T, want an *ExecError", err)
			}
			if q := (*got)[0].URL.Query(); q["command"][0] != "refresh" || q["command"][1] != "--all" ||
				q.Get("container") != "kelos-agent" {
				t.Fatalf("query %v", q)
			}
		})
	}
}

func TestRunConnectFailure(t *testing.T) {
	c := &kelos.Client{BaseURL: "http://127.0.0.1:1", Namespace: ns, HTTP: http.DefaultClient}
	var e *kelos.Error
	if err := c.Run(context.Background(), "p", "c", []string{"x"}); !errors.As(err, &e) || e.Op != "exec" {
		t.Fatalf("Run = %v, want an exec Error", err)
	}
}
