package kelos

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// opGetConfigMap is the observed operation of a ConfigMap read (the
// on-demand ask Sessions' templates).
const opGetConfigMap = "get-configmap"

// configMap is the part of a ConfigMap Gordon reads.
type configMap struct {
	Data map[string]string `json:"data"`
}

// ConfigMapData is the data of the ConfigMap of that name in the
// client's namespace (nil for one without data). A missing ConfigMap is
// NotFound (IsNotFound).
func (c *Client) ConfigMapData(ctx context.Context, name string) (map[string]string, error) {
	u := fmt.Sprintf("%s/api/v1/namespaces/%s/configmaps/%s", c.BaseURL, url.PathEscape(c.Namespace),
		url.PathEscape(name))
	var out configMap
	if err := c.do(ctx, opGetConfigMap, http.MethodGet, u, nil, nil, maxObjectBytes, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}
