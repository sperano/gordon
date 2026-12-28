package kelos

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
)

// Observed operations of the Session lifecycle Gordon owns (the global
// chat's Session).
const (
	opCreateSession = "create-session"
	opDryRunSession = "dry-run-create-session"
	opDeleteSession = "delete-session"
	opGetClaim      = "get-claim"
)

// KindSession is a Session's kind.
const KindSession = "Session"

func (c *Client) sessionCollection() string {
	return fmt.Sprintf("%s/apis/%s/%s/namespaces/%s/%s", c.BaseURL, Group, Version, url.PathEscape(c.Namespace),
		sessionResource)
}

// CreateSession creates the Session obj, a whole object built from a
// trusted template, in the client's namespace, and returns it as stored.
// A name taken is refused with AlreadyExists (IsAlreadyExists).
func (c *Client) CreateSession(ctx context.Context, obj map[string]any) (Session, error) {
	body, err := c.sessionBody(obj)
	if err != nil {
		return Session{}, &Error{Op: opCreateSession, Err: err}
	}
	var out Session
	err = c.do(ctx, opCreateSession, http.MethodPost, c.sessionCollection(), nil, body, maxObjectBytes, &out)
	return out, err
}

// DryRunCreateSession asks the API server whether it would admit
// CreateSession(obj) now, storing nothing: a server-side dry run
// (dryRun=All) runs validation and every admission policy, so a guard
// that refuses obj's spec refuses it here (IsRefused). The name is
// checked last: a name taken (IsAlreadyExists) means obj was admitted.
func (c *Client) DryRunCreateSession(ctx context.Context, obj map[string]any) error {
	body, err := c.sessionBody(obj)
	if err != nil {
		return &Error{Op: opDryRunSession, Err: err}
	}
	q := url.Values{"dryRun": {"All"}}
	return c.do(ctx, opDryRunSession, http.MethodPost, c.sessionCollection(), q, body, maxObjectBytes,
		&json.RawMessage{})
}

// sessionBody is obj as a Session of the client's namespace, encoded.
func (c *Client) sessionBody(obj map[string]any) ([]byte, error) {
	s := maps.Clone(obj)
	meta, _ := s["metadata"].(map[string]any) //nolint:errcheck // no metadata object: one is made
	meta = maps.Clone(meta)
	if meta == nil {
		meta = map[string]any{}
	}
	meta["namespace"] = c.Namespace
	s["apiVersion"], s["kind"], s["metadata"] = APIVersion, KindSession, meta
	return json.Marshal(s)
}

// DeleteSession deletes the Session of that name if its UID is still
// uid: one recreated under the name since is refused with a Conflict,
// which is returned. Its dependents (StatefulSet, pod, workspace claim)
// are deleted in the background; a Session already gone is not an
// error.
func (c *Client) DeleteSession(ctx context.Context, name, uid string) error {
	opts := deleteOptions{APIVersion: "v1", Kind: "DeleteOptions", PropagationPolicy: "Background",
		Preconditions: &preconditions{UID: uid}}
	body, err := json.Marshal(opts)
	if err != nil {
		return &Error{Op: opDeleteSession, Err: err}
	}
	err = c.do(ctx, opDeleteSession, http.MethodDelete, c.sessionURL(name), nil, body, maxObjectBytes, &json.RawMessage{})
	if IsNotFound(err) {
		return nil
	}
	return err
}

// ClaimExists reports whether the PersistentVolumeClaim of that name
// exists (terminating or not).
func (c *Client) ClaimExists(ctx context.Context, name string) (bool, error) {
	u := fmt.Sprintf("%s/api/v1/namespaces/%s/persistentvolumeclaims/%s", c.BaseURL, url.PathEscape(c.Namespace),
		url.PathEscape(name))
	err := c.do(ctx, opGetClaim, http.MethodGet, u, nil, nil, maxObjectBytes, &json.RawMessage{})
	switch {
	case IsNotFound(err):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}
