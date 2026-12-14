package kelos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
)

// Exec streams' channels and subprotocols (Kubernetes' remotecommand
// websocket protocol): each binary message starts with its channel.
const (
	execStdin  byte = 0
	execStdout byte = 1
	execStderr byte = 2
	execError  byte = 3
	// execClose (v5 only) closes the channel in the next byte.
	execClose byte = 255

	// ExecProtocolV5 can close stdin; v4 cannot, so a v4 stream's
	// CloseStdin does nothing.
	ExecProtocolV5 = "v5.channel.k8s.io"
	ExecProtocolV4 = "v4.channel.k8s.io"
)

// maxExecMessage caps one message read from an exec stream: a Session
// runtime's journal line is at most 4 MiB, JSON-escaped once more in
// transit.
const maxExecMessage = 16 << 20

// ExecStream is a command running in a pod's container: Write sends to
// its stdin, Read returns its stdout. Its stderr is dropped. Read and
// Write may run concurrently; neither may run concurrently with itself.
type ExecStream struct {
	conn     *websocket.Conn
	protocol string
	// ctx bounds every read and write: the stream's own context.
	ctx     context.Context
	pending []byte
	// err is the end of the stream, returned by every Read after it.
	err error
}

// ExecError is a command that ended with a failure status, or that the
// API server could not start (its error channel's Status).
type ExecError struct {
	Message string
}

func (e *ExecError) Error() string { return "exec: " + e.Message }

// Exec starts command in container of pod, in the client's namespace,
// with stdin and stdout attached. The stream lives until ctx ends or
// Close.
func (c *Client) Exec(ctx context.Context, pod, container string, command []string) (*ExecStream, error) {
	start := time.Now()
	s, err := c.exec(ctx, pod, container, command)
	c.observe(opExec, err, time.Since(start))
	return s, err
}

func (c *Client) exec(ctx context.Context, pod, container string, command []string) (*ExecStream, error) {
	q := url.Values{"container": {container}, "stdin": {"true"}, "stdout": {"true"}, "stderr": {"true"}}
	for _, arg := range command {
		q.Add("command", arg)
	}
	u := fmt.Sprintf("%s/api/v1/namespaces/%s/pods/%s/exec?%s", c.BaseURL, url.PathEscape(c.Namespace),
		url.PathEscape(pod), q.Encode())
	h := http.Header{}
	if err := c.authorizeHeader(h); err != nil {
		return nil, &Error{Op: opExec, Err: err}
	}
	conn, resp, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPClient: c.HTTP, HTTPHeader: h,
		Subprotocols: []string{ExecProtocolV5, ExecProtocolV4}})
	if err != nil {
		e := &Error{Op: opExec, Sent: !dialError(err), Err: err}
		if resp != nil {
			e.Status = resp.StatusCode
		}
		return nil, e
	}
	conn.SetReadLimit(maxExecMessage)
	return &ExecStream{conn: conn, protocol: conn.Subprotocol(), ctx: ctx}, nil
}

// Write sends p to the command's stdin.
func (s *ExecStream) Write(p []byte) (int, error) {
	msg := make([]byte, 0, len(p)+1)
	msg = append(append(msg, execStdin), p...)
	if err := s.conn.Write(s.ctx, websocket.MessageBinary, msg); err != nil {
		return 0, err
	}
	return len(p), nil
}

// CloseStdin closes the command's stdin (v5 only).
func (s *ExecStream) CloseStdin() error {
	if s.protocol != ExecProtocolV5 {
		return nil
	}
	return s.conn.Write(s.ctx, websocket.MessageBinary, []byte{execClose, execStdin})
}

// Read reads the command's stdout. It returns io.EOF once the command
// ended successfully, an *ExecError when it failed.
func (s *ExecStream) Read(p []byte) (int, error) {
	for len(s.pending) == 0 {
		if s.err != nil {
			return 0, s.err
		}
		s.next()
	}
	n := copy(p, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}

// next reads one message: stdout is kept for Read, the error channel's
// Status ends the stream, anything else is dropped.
func (s *ExecStream) next() {
	_, msg, err := s.conn.Read(s.ctx)
	switch {
	case websocket.CloseStatus(err) == websocket.StatusNormalClosure || errors.Is(err, io.EOF):
		s.err = io.EOF
		return
	case err != nil:
		s.err = err
		return
	case len(msg) == 0:
		return
	}
	switch msg[0] {
	case execStdout:
		s.pending = msg[1:]
	case execError:
		s.err = execStatus(msg[1:])
	}
}

// execStatus is the end an exec stream's error channel reports: io.EOF
// for Success, an *ExecError otherwise.
func execStatus(raw []byte) error {
	var st struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return &ExecError{Message: truncate(string(raw))}
	}
	if st.Status == "Success" {
		return io.EOF
	}
	return &ExecError{Message: truncate(st.Message)}
}

// Close ends the stream.
func (s *ExecStream) Close() error {
	return s.conn.Close(websocket.StatusNormalClosure, "")
}

// Run runs command in container of pod with no input, its output
// dropped, until it ends: nil once it ended successfully, an *ExecError
// when it failed, or the error that cut it short (ctx's end).
func (c *Client) Run(ctx context.Context, pod, container string, command []string) error {
	s, err := c.Exec(ctx, pod, container, command)
	if err != nil {
		return err
	}
	defer s.Close() //nolint:errcheck // the outcome is read already
	if err := s.CloseStdin(); err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, s)
	return err
}
