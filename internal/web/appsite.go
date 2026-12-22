package web

import (
	"net/http"
	"strconv"
)

// AppSiteAssociationPath is where iOS reads which apps open the host's
// links (universal links): the native client opens /tasks/<id>.
const AppSiteAssociationPath = "/.well-known/apple-app-site-association"

// AppID is the native iOS client's application identifier: its team id,
// then its bundle id.
const AppID = "SGHB6DGT2T.quebec.spe.Gordon"

// appSiteAssociation is the file at AppSiteAssociationPath: AppID opens
// the task pages, nothing else.
const appSiteAssociation = `{"applinks":{"details":[{"appIDs":["` + AppID + `"],"components":[{"/":"/tasks/*"}]}]}}`

// AppSiteAssociation answers AppSiteAssociationPath on GET and HEAD:
// plain JSON, never a redirect, revalidated on each read. It needs no
// build and reads no caller identity, so it may be routed without
// forward-auth (Apple's CDN and a device fetch it anonymously).
func AppSiteAssociation(w http.ResponseWriter, r *http.Request) {
	for k, v := range securityHeaders {
		w.Header().Set(k, v)
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(appSiteAssociation)))
	w.Header().Set("Cache-Control", cacheRevalidate)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(appSiteAssociation))
}
