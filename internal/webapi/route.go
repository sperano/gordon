package webapi

import (
	"net/http"
	"strings"
)

// Route names of the web mode's requests (Route), the route label of
// its request metrics.
const (
	RouteApp           = "app"
	RouteGraphQL       = "graphql"
	RouteGraphQLStream = "graphql_stream"
	RouteTaskEvents    = "task_events"
	RouteAttachment    = "attachment"
	RouteUpload        = "upload"
	RouteChat          = "chat"
	RouteAPIOther      = "api_other"
)

// routeNames matches a request's path as routes does, its handler the
// route's name.
var routeNames = func() *http.ServeMux {
	mux := http.NewServeMux()
	for pattern, name := range map[string]string{PathGraphQL: RouteGraphQL, PathTaskEvents: RouteTaskEvents,
		PathAttachment: RouteAttachment, PathUploads: RouteUpload, PathChat: RouteChat, Prefix: RouteAPIOther} {
		mux.Handle(pattern, routeName(name))
	}
	return mux
}()

// routeName is a route's name, as a handler routeNames can return.
type routeName string

func (routeName) ServeHTTP(http.ResponseWriter, *http.Request) {}

// Route names r's route (a Route* constant: RouteApp outside the API) and
// whether it is a long-lived event stream: a task's events, or a GraphQL
// operation POSTed for server-sent events (subscribe).
func Route(r *http.Request) (name string, stream bool) {
	if !strings.HasPrefix(r.URL.Path, Prefix) && r.URL.Path != PathChat {
		return RouteApp, false
	}
	h, _ := routeNames.Handler(r)
	n, ok := h.(routeName)
	switch {
	case !ok:
		return RouteAPIOther, false
	case n == RouteGraphQL && r.Method == http.MethodPost && wantsStream(r):
		return RouteGraphQLStream, true
	case n == RouteTaskEvents:
		return RouteTaskEvents, r.Method == http.MethodGet
	}
	return string(n), false
}
