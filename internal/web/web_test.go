package web

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

const (
	indexHTML = "<!doctype html><title>gordon</title>"
	appJS     = "console.log(1)"
	initJS    = "(function(){})()"
)

func build() fstest.MapFS {
	return fstest.MapFS{
		".gitkeep":                {Data: nil},
		Index:                     {Data: []byte(indexHTML)},
		"theme-init.js":           {Data: []byte(initJS)},
		"assets/index-abc123.js":  {Data: []byte(appJS)},
		"assets/.hidden":          {Data: []byte("x")},
		"assets/sub/deep-0001.js": {Data: []byte(appJS)},
	}
}

func handler(t *testing.T, files fs.FS) *Handler {
	t.Helper()
	h, err := New(files)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

func get(h http.Handler, method, target string, header http.Header) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for k, v := range header {
		r.Header[k] = v
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestServesBuildFiles(t *testing.T) {
	h := handler(t, build())
	cases := []struct {
		target, body, contentType, cache string
	}{
		{"/", indexHTML, "text/html; charset=utf-8", cacheRevalidate},
		{"/index.html", indexHTML, "text/html; charset=utf-8", cacheRevalidate},
		{"/theme-init.js", initJS, "text/javascript; charset=utf-8", cacheRevalidate},
		{"/assets/index-abc123.js", appJS, "text/javascript; charset=utf-8", cacheImmutable},
		{"/assets/sub/deep-0001.js", appJS, "text/javascript; charset=utf-8", cacheImmutable},
		{"/assets/../theme-init.js", initJS, "text/javascript; charset=utf-8", cacheRevalidate},
	}
	for _, c := range cases {
		t.Run(c.target, func(t *testing.T) {
			w := get(h, http.MethodGet, c.target, nil)
			if w.Code != http.StatusOK || w.Body.String() != c.body {
				t.Fatalf("GET %s = %d %q, want 200 %q", c.target, w.Code, w.Body.String(), c.body)
			}
			if got := w.Header().Get("Content-Type"); got != c.contentType {
				t.Errorf("Content-Type = %q, want %q", got, c.contentType)
			}
			if got := w.Header().Get("Cache-Control"); got != c.cache {
				t.Errorf("Cache-Control = %q, want %q", got, c.cache)
			}
			if got := w.Header().Get("Last-Modified"); got != "" {
				t.Errorf("Last-Modified = %q, want none", got)
			}
		})
	}
}

func TestClientRoutesGetTheEntryPage(t *testing.T) {
	h := handler(t, build())
	for _, target := range []string{"/inbox", "/tasks/2041", "/builds", "/projects/courge/board/", "/assets-not"} {
		w := get(h, http.MethodGet, target, nil)
		if w.Code != http.StatusOK || w.Body.String() != indexHTML {
			t.Errorf("GET %s = %d %q, want the entry page", target, w.Code, w.Body.String())
		}
		if got := w.Header().Get("Cache-Control"); got != cacheRevalidate {
			t.Errorf("GET %s Cache-Control = %q, want %q", target, got, cacheRevalidate)
		}
	}
}

func TestMissingFilesAndDotfilesAreNotFound(t *testing.T) {
	h := handler(t, build())
	for _, target := range []string{"/favicon.ico", "/assets/index-gone.js", "/assets/later", "/.gitkeep",
		"/assets/.hidden", "/.git/config", "/tasks/v1.2"} {
		if w := get(h, http.MethodGet, target, nil); w.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %q, want 404", target, w.Code, w.Body.String())
		}
	}
}

func TestOnlyGetAndHead(t *testing.T) {
	h := handler(t, build())
	w := get(h, http.MethodHead, "/", nil)
	if w.Code != http.StatusOK || w.Body.Len() != 0 || w.Header().Get("Content-Length") != "36" {
		t.Fatalf("HEAD / = %d, body %q, length %q; want 200, no body, 36", w.Code, w.Body.String(),
			w.Header().Get("Content-Length"))
	}
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		w := get(h, method, "/", nil)
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s / = %d Allow %q, want 405 GET, HEAD", method, w.Code, w.Header().Get("Allow"))
		}
	}
}

func TestETagRevalidates(t *testing.T) {
	h := handler(t, build())
	etag := get(h, http.MethodGet, "/", nil).Header().Get("ETag")
	// The first 16 bytes of the SHA-256 of indexHTML, hex.
	sum := sha256.Sum256([]byte(indexHTML))
	if want := `"` + hex.EncodeToString(sum[:16]) + `"`; etag != want {
		t.Fatalf("ETag = %q, want %q", etag, want)
	}
	if other := get(h, http.MethodGet, "/theme-init.js", nil).Header().Get("ETag"); other == etag {
		t.Fatalf("two files share the ETag %s", etag)
	}
	w := get(h, http.MethodGet, "/tasks/1", http.Header{"If-None-Match": {etag}})
	if w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Fatalf("revalidated GET = %d %q, want 304 with no body", w.Code, w.Body.String())
	}
	if w := get(h, http.MethodGet, "/", http.Header{"If-None-Match": {`"stale"`}}); w.Code != http.StatusOK {
		t.Fatalf("stale ETag GET = %d, want 200", w.Code)
	}
}

func TestSecurityHeadersOnEveryAnswer(t *testing.T) {
	h := handler(t, build())
	unbuilt := handler(t, fstest.MapFS{".gitkeep": {}})
	answers := map[string]*httptest.ResponseRecorder{
		"file":      get(h, http.MethodGet, "/", nil),
		"not found": get(h, http.MethodGet, "/x.png", nil),
		"method":    get(h, http.MethodPost, "/", nil),
		"not built": get(unbuilt, http.MethodGet, "/", nil),
	}
	for name, w := range answers {
		for k, v := range securityHeaders {
			if got := w.Header().Get(k); got != v {
				t.Errorf("%s: %s = %q, want %q", name, k, got, v)
			}
		}
	}
	if got := securityHeaders["Content-Security-Policy"]; got != "default-src 'self'; script-src 'self'; "+
		"style-src 'self'; img-src 'self' data: https://assets.spe.quebec; connect-src 'self'; object-src 'none'; base-uri 'none'; "+
		"form-action 'self'; frame-ancestors 'none'" {
		t.Errorf("Content-Security-Policy = %q", got)
	}
}

func TestWithoutABuild(t *testing.T) {
	h := handler(t, fstest.MapFS{".gitkeep": {}})
	if err := h.Built(); !errors.Is(err, ErrNotBuilt) {
		t.Fatalf("Built() = %v, want ErrNotBuilt", err)
	}
	for _, target := range []string{"/", "/inbox", "/assets/x.js"} {
		w := get(h, http.MethodGet, target, nil)
		if w.Code != http.StatusServiceUnavailable || w.Body.String() != "web app not built\n" {
			t.Errorf("GET %s = %d %q, want 503 web app not built", target, w.Code, w.Body.String())
		}
	}
	if err := handler(t, build()).Built(); err != nil {
		t.Fatalf("Built() with an entry page = %v, want nil", err)
	}
}

func TestNewReportsAnUnreadableBuild(t *testing.T) {
	if _, err := New(brokenFS{}); err == nil || err.Error() != "open .: unreadable" {
		t.Fatalf("New(broken) = %v, want the walk error", err)
	}
}

type brokenFS struct{}

func (brokenFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: errors.New("unreadable")}
}

func TestEmbeddedDistIsTheBuildOrThePlaceholder(t *testing.T) {
	h := handler(t, Dist())
	if _, ok := h.etags[".gitkeep"]; !ok {
		t.Fatalf("embedded dist lacks .gitkeep: %v", h.etags)
	}
	if h.Built() == nil {
		if _, ok := h.etags["theme-init.js"]; !ok {
			t.Fatalf("embedded build lacks theme-init.js: %v", h.etags)
		}
	}
}
