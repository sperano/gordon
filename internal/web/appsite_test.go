package web

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"testing"
)

// wantAssociation is the file iOS reads: the client opens the task pages.
const wantAssociation = `{"applinks":{"details":[{"appIDs":["SGHB6DGT2T.quebec.spe.Gordon"],` +
	`"components":[{"/":"/tasks/*"}]}]}}`

func TestAppSiteAssociationServesTheFile(t *testing.T) {
	w := get(http.HandlerFunc(AppSiteAssociation), http.MethodGet, AppSiteAssociationPath, nil)
	if w.Code != http.StatusOK || w.Body.String() != wantAssociation {
		t.Fatalf("GET = %d %q, want 200 %q", w.Code, w.Body.String(), wantAssociation)
	}
	want := map[string]string{
		"Content-Type":           "application/json",
		"Content-Length":         strconv.Itoa(len(wantAssociation)),
		"Cache-Control":          cacheRevalidate,
		"X-Content-Type-Options": "nosniff",
		"Location":               "",
	}
	for k, v := range want {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	var parsed any
	if err := json.Unmarshal(w.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	wantParsed := map[string]any{"applinks": map[string]any{"details": []any{map[string]any{
		"appIDs":     []any{"SGHB6DGT2T.quebec.spe.Gordon"},
		"components": []any{map[string]any{"/": "/tasks/*"}},
	}}}}
	if !reflect.DeepEqual(parsed, wantParsed) {
		t.Errorf("body = %v, want %v", parsed, wantParsed)
	}
}

func TestAppSiteAssociationHeadSendsNoBody(t *testing.T) {
	w := get(http.HandlerFunc(AppSiteAssociation), http.MethodHead, AppSiteAssociationPath, nil)
	if w.Code != http.StatusOK || w.Body.Len() != 0 || w.Header().Get("Content-Type") != "application/json" ||
		w.Header().Get("Content-Length") != strconv.Itoa(len(wantAssociation)) {
		t.Errorf("HEAD = %d %q %v, want 200, no body, the GET's headers", w.Code, w.Body.String(), w.Header())
	}
}

func TestAppSiteAssociationRefusesOtherMethods(t *testing.T) {
	w := get(http.HandlerFunc(AppSiteAssociation), http.MethodPost, AppSiteAssociationPath, nil)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST = %d Allow %q, want 405 Allow GET, HEAD", w.Code, w.Header().Get("Allow"))
	}
}

// TestBuildHandlerHidesTheWellKnownDirectory: the app's handler answers
// 404 to a dotted segment, which is why the muxes route the file apart.
func TestBuildHandlerHidesTheWellKnownDirectory(t *testing.T) {
	if w := get(handler(t, build()), http.MethodGet, AppSiteAssociationPath, nil); w.Code != http.StatusNotFound {
		t.Errorf("build handler GET %s = %d, want 404", AppSiteAssociationPath, w.Code)
	}
}
