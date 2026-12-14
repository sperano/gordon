package webapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouteNamesEachRequest(t *testing.T) {
	cases := []struct {
		method, path, accept string
		route                string
		stream               bool
	}{
		{http.MethodGet, "/", "", RouteApp, false},
		{http.MethodGet, "/tasks/12", "", RouteApp, false},
		{http.MethodGet, "/assets/app.js", "", RouteApp, false},
		{http.MethodGet, "/v2/other", "", RouteApp, false},
		{http.MethodPost, PathGraphQL, "", RouteGraphQL, false},
		{http.MethodPost, PathGraphQL, "application/json", RouteGraphQL, false},
		{http.MethodPost, PathGraphQL, contentEventStream, RouteGraphQLStream, true},
		{http.MethodGet, PathGraphQL, contentEventStream, RouteGraphQL, false},
		{http.MethodGet, "/api/tasks/7/events", "", RouteTaskEvents, true},
		{http.MethodPost, "/api/tasks/7/events", "", RouteTaskEvents, false},
		{http.MethodGet, "/api/attachments/3", "", RouteAttachment, false},
		{http.MethodPost, PathUploads, "", RouteUpload, false},
		{http.MethodGet, "/v2/chat", "", RouteApp, false},
		{http.MethodGet, "/api/nothing", "", RouteAPIOther, false},
		{http.MethodGet, "/api/tasks/7/events/more", "", RouteAPIOther, false},
		{http.MethodGet, "/api//graphql", "", RouteAPIOther, false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.path, nil)
		if c.accept != "" {
			r.Header.Set("Accept", c.accept)
		}
		route, stream := Route(r)
		if route != c.route || stream != c.stream {
			t.Errorf("%s %s (Accept %q) = %s, %v; want %s, %v", c.method, c.path, c.accept, route, stream,
				c.route, c.stream)
		}
	}
}
