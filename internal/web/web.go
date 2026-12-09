// Package web serves Gordon's web app: the Svelte build under web/,
// embedded from dist/ (written there by `npm run build` in web/; the
// Dockerfile builds it before the Go binary). A binary built without it
// embeds only dist/.gitkeep and answers every page with 503.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var dist embed.FS

// Index is the app's entry page, served for every client-side route.
const Index = "index.html"

// assetsPrefix holds the build's content-hashed files.
const assetsPrefix = "assets/"

// Cache policies: a hashed asset never changes; everything else is
// revalidated against its ETag on each load, so a deployment shows at
// once.
const (
	cacheImmutable  = "public, max-age=31536000, immutable"
	cacheRevalidate = "no-cache"
)

// securityHeaders go on every answer. Scripts, styles and requests stay on
// Gordon; images may also use the public account-avatar origin used by Vikunja.
var securityHeaders = map[string]string{
	"Content-Security-Policy": "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: https://assets.spe.quebec; " +
		"connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'",
	"X-Content-Type-Options": "nosniff",
	"Referrer-Policy":        "same-origin",
}

// zeroTime makes ServeContent send no Last-Modified.
var zeroTime time.Time

// ErrNotBuilt is the readiness error of a binary without the web app.
var ErrNotBuilt = errors.New("web app not built")

// Dist is the embedded build.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // dist is a fixed, valid directory name
	}
	return sub
}

// Handler serves a build's files.
type Handler struct {
	files fs.FS
	etags map[string]string
}

// New serves files, hashing each once for its ETag.
func New(files fs.FS) (*Handler, error) {
	h := &Handler{files: files, etags: map[string]string{}}
	err := fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(files, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		h.etags[p] = `"` + hex.EncodeToString(sum[:16]) + `"`
		return nil
	})
	return h, err
}

// Built is nil once the build has its entry page, ErrNotBuilt otherwise.
func (h *Handler) Built() error {
	if _, ok := h.etags[Index]; !ok {
		return ErrNotBuilt
	}
	return nil
}

// ServeHTTP answers GET and HEAD: a file of the build, the entry page for
// a client-side route (a path with no extension outside assets/), 404 for
// any other missing file or a dotfile, and 503 without a build.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	for k, v := range securityHeaders {
		w.Header().Set(k, v)
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := h.Built(); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	name, ok := h.resolve(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	h.serveFile(w, r, name)
}

// resolve maps a request path to the build file it serves.
func (h *Handler) resolve(urlPath string) (string, bool) {
	name := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if name == "" {
		return Index, true
	}
	for _, segment := range strings.Split(name, "/") {
		if strings.HasPrefix(segment, ".") {
			return "", false
		}
	}
	if _, ok := h.etags[name]; ok {
		return name, true
	}
	if strings.HasPrefix(name, assetsPrefix) || path.Ext(name) != "" {
		return "", false
	}
	return Index, true
}

func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request, name string) {
	f, err := h.files.Open(name)
	if err != nil {
		http.Error(w, "file unreadable", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	content, ok := f.(io.ReadSeeker)
	if !ok {
		http.Error(w, "file unreadable", http.StatusInternalServerError)
		return
	}
	cache := cacheRevalidate
	if strings.HasPrefix(name, assetsPrefix) {
		cache = cacheImmutable
	}
	w.Header().Set("Cache-Control", cache)
	w.Header().Set("ETag", h.etags[name])
	// The name gives the Content-Type; the zero time sends no
	// Last-Modified (embedded files have none), so the ETag validates.
	http.ServeContent(w, r, name, zeroTime, content)
}
