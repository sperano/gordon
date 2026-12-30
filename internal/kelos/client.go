package kelos

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

// In-cluster defaults: the API server's Service and the pod's projected
// ServiceAccount token and CA.
const (
	InClusterURL       = "https://kubernetes.default.svc"
	InClusterTokenFile = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	InClusterCAFile    = "/var/run/secrets/kubernetes.io/serviceaccount/ca.crt"
)

// Response caps: a Task (its prompt holds the task comments) and one list
// page.
const (
	maxObjectBytes = 4 << 20
	maxListBytes   = 32 << 20
	// listPageSize bounds one list page; continue tokens fetch the rest.
	listPageSize = 250
	// minListPageSize is the largest page sure to fit maxListBytes: a
	// page over the cap is asked again at half the size, down to it.
	minListPageSize = maxListBytes / maxObjectBytes
	// maxListPages stops a list that never ends (a misbehaving server).
	maxListPages = 400
	// maxListTotalBytes caps the pages one List keeps, so a namespace
	// of large Tasks fails the list instead of exhausting the worker's
	// memory: over a thousand Tasks at the default comments cap.
	maxListTotalBytes = 256 << 20
	// maxMessageBytes caps the API server message an error keeps.
	maxMessageBytes = 512
)

// Kubernetes Status reasons Gordon tells apart.
const (
	ReasonAlreadyExists = "AlreadyExists"
	ReasonNotFound      = "NotFound"
)

// Observer records one API request: its operation, result and duration.
type Observer func(op, result string, d time.Duration)

// Client reads and creates Tasks, reads, creates, patches and deletes
// Sessions, reads PersistentVolumeClaims and execs into pods, in one
// namespace.
type Client struct {
	BaseURL   string
	Namespace string
	// TokenFile is re-read for every request: projected ServiceAccount
	// tokens rotate. "" sends no Authorization header (tests).
	TokenFile string
	HTTP      *http.Client
	Observe   Observer
}

// NewHTTPClient returns an HTTP client trusting caFile ("" keeps the
// system roots) with the given per-request timeout.
func NewHTTPClient(caFile string, timeout time.Duration) (*http.Client, error) {
	def, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, fmt.Errorf("http.DefaultTransport is a %T, not an *http.Transport", http.DefaultTransport)
	}
	tr := def.Clone()
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s: no certificate", caFile)
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return &http.Client{Transport: tr, Timeout: timeout}, nil
}

// Error is a failed API request.
type Error struct {
	Op     string
	Status int
	// Reason is the Kubernetes Status reason (AlreadyExists, Invalid, ...).
	Reason  string
	Message string
	// Sent is true when the request may have reached the API server
	// (anything past dialing): a create may then have been applied.
	Sent bool
	Err  error
}

func (e *Error) Error() string {
	msg := "kelos " + e.Op
	if e.Status != 0 {
		msg += fmt.Sprintf(": HTTP %d", e.Status)
	}
	if e.Reason != "" {
		msg += " " + e.Reason
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }

func asError(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// IsConflict reports a write refused with a Conflict: a name taken, or
// an object changed since the version the write was conditional on.
func IsConflict(err error) bool {
	e, ok := asError(err)
	return ok && e.Status == http.StatusConflict
}

// IsAlreadyExists reports a create refused because the name is taken.
func IsAlreadyExists(err error) bool {
	e, ok := asError(err)
	return ok && e.Status == http.StatusConflict && e.Reason == ReasonAlreadyExists
}

// IsNotFound reports a Task that does not exist.
func IsNotFound(err error) bool {
	e, ok := asError(err)
	return ok && e.Status == http.StatusNotFound
}

// IsRefused reports a request the API server or admission refused as
// such (invalid, forbidden, denied by a policy): retrying cannot help.
func IsRefused(err error) bool {
	e, ok := asError(err)
	if !ok {
		return false
	}
	switch e.Status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
		http.StatusMethodNotAllowed, http.StatusUnprocessableEntity, http.StatusRequestEntityTooLarge:
		return true
	}
	return false
}

// IsAmbiguous reports a write whose outcome is unknown: the request may
// have been applied (a transport error after sending, a 5xx or a timeout,
// or a success answer that could not be read).
func IsAmbiguous(err error) bool {
	e, ok := asError(err)
	if !ok {
		return false
	}
	return e.Sent && (e.Status < http.StatusMultipleChoices || e.Status >= http.StatusInternalServerError)
}

func (c *Client) collection() string {
	return fmt.Sprintf("%s/apis/%s/%s/namespaces/%s/%s", c.BaseURL, Group, Version, url.PathEscape(c.Namespace), resource)
}

// Create creates t in the client's namespace and returns it as stored.
func (c *Client) Create(ctx context.Context, t Task) (Task, error) {
	t.APIVersion, t.Kind, t.Metadata.Namespace = APIVersion, KindTask, c.Namespace
	body, err := json.Marshal(t)
	if err != nil {
		return Task{}, &Error{Op: "create", Err: err}
	}
	var out Task
	err = c.do(ctx, "create", http.MethodPost, c.collection(), nil, body, maxObjectBytes, &out)
	return out, err
}

// CreateObject creates the Task obj, a whole Task object Gordon did not
// build field by field (a template's render, whose fields Task does not
// all model), in the client's namespace, and returns it as stored.
func (c *Client) CreateObject(ctx context.Context, obj map[string]any) (Task, error) {
	t := maps.Clone(obj)
	meta, _ := t["metadata"].(map[string]any) //nolint:errcheck // no metadata object: one is made
	meta = maps.Clone(meta)
	if meta == nil {
		meta = map[string]any{}
	}
	meta["namespace"] = c.Namespace
	t["apiVersion"], t["kind"], t["metadata"] = APIVersion, KindTask, meta
	body, err := json.Marshal(t)
	if err != nil {
		return Task{}, &Error{Op: "create", Err: err}
	}
	var out Task
	err = c.do(ctx, "create", http.MethodPost, c.collection(), nil, body, maxObjectBytes, &out)
	return out, err
}

// Get reads the Task of that name, and its raw JSON.
func (c *Client) Get(ctx context.Context, name string) (Task, json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.do(ctx, "get", http.MethodGet, c.collection()+"/"+url.PathEscape(name), nil, nil, maxObjectBytes, &raw); err != nil {
		return Task{}, nil, err
	}
	var t Task
	if err := json.Unmarshal(raw, &t); err != nil {
		return Task{}, nil, &Error{Op: "get", Err: err}
	}
	return t, raw, nil
}

// deleteOptions is the body of a Task delete.
type deleteOptions struct {
	APIVersion        string         `json:"apiVersion"`
	Kind              string         `json:"kind"`
	PropagationPolicy string         `json:"propagationPolicy"`
	Preconditions     *preconditions `json:"preconditions,omitempty"`
}

type preconditions struct {
	UID string `json:"uid"`
}

// Delete deletes the Task of that name with its Job and pods
// (propagationPolicy Background); a Task already gone is not an error.
// With a uid (the Task as listed), the API server deletes only that Task:
// one recreated under the name since is refused with a Conflict, which is
// returned.
func (c *Client) Delete(ctx context.Context, name, uid string) error {
	opts := deleteOptions{APIVersion: "v1", Kind: "DeleteOptions", PropagationPolicy: "Background"}
	if uid != "" {
		opts.Preconditions = &preconditions{UID: uid}
	}
	body, err := json.Marshal(opts)
	if err != nil {
		return &Error{Op: "delete", Err: err}
	}
	err = c.do(ctx, "delete", http.MethodDelete, c.collection()+"/"+url.PathEscape(name), nil, body, maxObjectBytes, &json.RawMessage{})
	if IsNotFound(err) {
		return nil
	}
	return err
}

type taskList struct {
	Metadata struct {
		Continue string `json:"continue"`
	} `json:"metadata"`
	Items []Task `json:"items"`
}

// errTooLarge is a response over its byte cap.
var errTooLarge = errors.New("response too large")

// List returns every Task matching selector ("" for all), page by page.
// A page over maxListBytes (large Tasks) is read again in smaller pages;
// pages over maxListTotalBytes in all fail the list.
func (c *Client) List(ctx context.Context, selector string) ([]Task, error) {
	var out []Task
	token, size, total := "", listPageSize, 0
	// Only pages read count against maxListPages: the size retries are
	// bounded anyway, size never growing back.
	for pages := 0; pages < maxListPages; {
		q := url.Values{"limit": {fmt.Sprint(size)}}
		if selector != "" {
			q.Set("labelSelector", selector)
		}
		if token != "" {
			q.Set("continue", token)
		}
		var data json.RawMessage
		err := c.do(ctx, "list", http.MethodGet, c.collection(), q, nil, maxListBytes, &data)
		if errors.Is(err, errTooLarge) && size > minListPageSize {
			size = max(size/2, minListPageSize)
			continue
		}
		if err != nil {
			return nil, err
		}
		if total += len(data); total > maxListTotalBytes {
			return nil, &Error{Op: "list", Err: fmt.Errorf("%w: list over %d bytes", errTooLarge, maxListTotalBytes)}
		}
		var page taskList
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, &Error{Op: "list", Err: err}
		}
		pages++
		out = append(out, page.Items...)
		if token = page.Metadata.Continue; token == "" {
			return out, nil
		}
	}
	return nil, &Error{Op: "list", Err: fmt.Errorf("more than %d pages", maxListPages)}
}

// status is a Kubernetes Status body.
type status struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

func (c *Client) do(ctx context.Context, op, method, u string, q url.Values, body []byte, limit int64, out any) error {
	return c.doAs(ctx, op, method, u, q, contentJSON, body, limit, out)
}

// Request body content types.
const (
	contentJSON       = "application/json"
	contentMergePatch = "application/merge-patch+json"
)

// doAs is do with the body sent as contentType.
func (c *Client) doAs(ctx context.Context, op, method, u string, q url.Values, contentType string, body []byte,
	limit int64, out any) error {
	start := time.Now()
	err := c.send(ctx, op, method, u, q, contentType, body, limit, out)
	c.observe(op, err, time.Since(start))
	return err
}

func (c *Client) send(ctx context.Context, op, method, u string, q url.Values, contentType string, body []byte,
	limit int64, out any) error {
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return &Error{Op: op, Err: err}
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if err := c.authorize(req); err != nil {
		return &Error{Op: op, Err: err}
	}
	if err := ctx.Err(); err != nil {
		return &Error{Op: op, Err: err} // ended before the request left
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return &Error{Op: op, Sent: !dialError(err), Err: err}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return &Error{Op: op, Status: resp.StatusCode, Sent: true, Err: err}
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		var st status
		_ = json.Unmarshal(data, &st) //nolint:errcheck // a body that is no Status keeps the code alone
		return &Error{Op: op, Status: resp.StatusCode, Reason: st.Reason, Message: truncate(st.Message), Sent: true}
	}
	if int64(len(data)) > limit {
		return &Error{Op: op, Status: resp.StatusCode, Sent: true, Err: fmt.Errorf("%w: over %d bytes", errTooLarge, limit)}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &Error{Op: op, Status: resp.StatusCode, Sent: true, Err: err}
	}
	return nil
}

func (c *Client) authorize(req *http.Request) error {
	return c.authorizeHeader(req.Header)
}

// authorizeHeader sets h's bearer token, read from TokenFile (none when
// it is "").
func (c *Client) authorizeHeader(h http.Header) error {
	if c.TokenFile == "" {
		return nil
	}
	b, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return fmt.Errorf("token: %w", err)
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return fmt.Errorf("token: %s is empty", c.TokenFile)
	}
	h.Set("Authorization", "Bearer "+token)
	return nil
}

// dialError reports a failure to connect: the request never left.
func dialError(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// truncate caps s at maxMessageBytes, cut on a rune boundary so the
// message stays valid UTF-8.
func truncate(s string) string {
	if len(s) <= maxMessageBytes {
		return s
	}
	end := maxMessageBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "…"
}

// Results of an observed request.
const (
	ResultOK       = "ok"
	ResultNotFound = "not_found"
	ResultRefused  = "refused"
	ResultError    = "error"
	// ResultTooLarge is a response over its byte cap: a list page read
	// again smaller, not an API failure.
	ResultTooLarge = "too_large"
)

// Results lists every result an observer may get, for bounded labels.
var Results = []string{ResultOK, ResultNotFound, ResultRefused, ResultError, ResultTooLarge}

// Ops lists every observed operation.
var Ops = []string{"create", "get", "list", "delete", opGetSession, opPatchSession, opCreateSession, opDryRunSession,
	opDeleteSession, opGetClaim, opExec, opApplySecret, opGetConfigMap, opGetPod, opDeletePod}

func (c *Client) observe(op string, err error, d time.Duration) {
	if c.Observe == nil {
		return
	}
	result := ResultOK
	switch {
	case err == nil:
	case IsNotFound(err):
		result = ResultNotFound
	case IsRefused(err) || IsAlreadyExists(err):
		result = ResultRefused
	case errors.Is(err, errTooLarge):
		result = ResultTooLarge
	default:
		result = ResultError
	}
	c.Observe(op, result, d)
}
