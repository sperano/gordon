package kelos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Observed operations on a Session's pod (a restart's).
const (
	opGetPod    = "get-pod"
	opDeletePod = "delete-pod"
)

// Pod is the part of a pod Gordon reads to restart a Session: its name,
// UID and creation and deletion times.
type Pod struct {
	Metadata Metadata `json:"metadata"`
}

func (c *Client) podURL(name string) string {
	return fmt.Sprintf("%s/api/v1/namespaces/%s/pods/%s", c.BaseURL, url.PathEscape(c.Namespace), url.PathEscape(name))
}

// GetPod reads the pod of that name in the client's namespace.
func (c *Client) GetPod(ctx context.Context, name string) (Pod, error) {
	var p Pod
	err := c.do(ctx, opGetPod, http.MethodGet, c.podURL(name), nil, nil, maxObjectBytes, &p)
	return p, err
}

// DeletePod deletes the pod of that name if its UID is still uid: one
// made again under the name since is refused with a Conflict, which is
// returned. A pod already gone is not an error. Its controller (a
// Session's StatefulSet) makes it again.
func (c *Client) DeletePod(ctx context.Context, name, uid string) error {
	opts := deleteOptions{APIVersion: "v1", Kind: "DeleteOptions", PropagationPolicy: "Background",
		Preconditions: &preconditions{UID: uid}}
	body, err := json.Marshal(opts)
	if err != nil {
		return &Error{Op: opDeletePod, Err: err}
	}
	err = c.do(ctx, opDeletePod, http.MethodDelete, c.podURL(name), nil, body, maxObjectBytes, &json.RawMessage{})
	if IsNotFound(err) {
		return nil
	}
	return err
}
