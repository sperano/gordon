package kelos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Secret apply: the request's operation name, its content type, the
// field manager that owns what Gordon applies and the type of the Secret.
const (
	opApplySecret     = "apply-secret"
	contentApplyPatch = "application/apply-patch+yaml"
	fieldManager      = "gordon"
	secretAPIVersion  = "v1"
	secretKind        = "Secret"
	secretTypeOpaque  = "Opaque"
)

// secret is the Secret ApplySecret applies; encoding/json writes each
// value of Data in base64, as the API takes it.
type secret struct {
	APIVersion string            `json:"apiVersion"`
	Kind       string            `json:"kind"`
	Metadata   Metadata          `json:"metadata"`
	Type       string            `json:"type"`
	Data       map[string][]byte `json:"data"`
}

func (c *Client) secretURL(name string) string {
	return fmt.Sprintf("%s/api/%s/namespaces/%s/secrets/%s", c.BaseURL, secretAPIVersion,
		url.PathEscape(c.Namespace), url.PathEscape(name))
}

// ApplySecret makes the Opaque Secret name of the client's namespace hold
// exactly data, creating it or replacing what an earlier apply wrote (a
// server-side apply, forced: Gordon owns the Secrets it applies). It reads
// nothing, so it needs create and patch on Secrets and no get. Applying
// the same data again changes nothing.
func (c *Client) ApplySecret(ctx context.Context, name string, data map[string][]byte) error {
	body, err := json.Marshal(secret{APIVersion: secretAPIVersion, Kind: secretKind,
		Metadata: Metadata{Name: name, Namespace: c.Namespace}, Type: secretTypeOpaque, Data: data})
	if err != nil {
		return &Error{Op: opApplySecret, Err: err}
	}
	q := url.Values{"fieldManager": {fieldManager}, "force": {"true"}}
	// The answer is the stored Secret: decoded into nothing and kept nowhere.
	return c.doAs(ctx, opApplySecret, http.MethodPatch, c.secretURL(name), q, contentApplyPatch, body,
		maxObjectBytes, &struct{}{})
}
