package webapi

import (
	"errors"
	"net/http"
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

func attachmentStore() *graphtest.Store {
	return &graphtest.Store{
		Attachments: map[int64][]store.StoredAttachment{1: {
			{ID: 7, FileName: "shot.png", ContentType: "image/png", Bytes: 10},
			{ID: 8, FileName: `page "x".html`, ContentType: "text/html", Bytes: 6},
			{ID: 9, FileName: "logo.svg", ContentType: "image/svg+xml", Bytes: 5},
			{ID: 10, FileName: "big.iso", Missing: store.MissingTooLarge},
		}},
		Content: map[int64][]byte{7: []byte("0123456789"), 8: []byte("<html>"), 9: []byte("<svg>")},
	}
}

func TestAttachmentServesItsContent(t *testing.T) {
	s := attachmentStore()
	h := New(Config{Store: s, Attachments: s, Owner: owner}).Handler()
	rec := serve(h, http.MethodGet, "/api/attachments/7", owner, "")
	if rec.Code != http.StatusOK || rec.Body.String() != "0123456789" {
		t.Fatalf("image: %d %q", rec.Code, rec.Body.String())
	}
	for k, want := range map[string]string{"Content-Type": "image/png", "Content-Disposition": "inline; filename=shot.png",
		"Content-Length": "10", "Content-Security-Policy": attachmentCSP, "X-Content-Type-Options": "nosniff"} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("image %s = %q, want %q", k, got, want)
		}
	}
	html := serve(h, http.MethodGet, "/api/attachments/8", owner, "")
	if html.Header().Get("Content-Type") != octetStream ||
		html.Header().Get("Content-Disposition") != `attachment; filename="page \"x\".html"` {
		t.Errorf("HTML served as %q, %q; want a download", html.Header().Get("Content-Type"),
			html.Header().Get("Content-Disposition"))
	}
	svg := serve(h, http.MethodGet, "/api/attachments/9", owner, "")
	for k, want := range map[string]string{"Content-Type": "image/svg+xml", "Content-Disposition": "inline; filename=logo.svg",
		"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox",
		"X-Content-Type-Options":  "nosniff"} {
		if got := svg.Header().Get(k); got != want {
			t.Errorf("svg %s = %q, want %q", k, got, want)
		}
	}
	if rec := serve(h, http.MethodHead, "/api/attachments/7", owner, ""); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HEAD: %d with %d bytes", rec.Code, rec.Body.Len())
	}
}

func TestAttachmentRefusals(t *testing.T) {
	s := attachmentStore()
	h := New(Config{Store: s, Attachments: s, Owner: owner}).Handler()
	wantRefusal(t, serve(h, http.MethodGet, "/api/attachments/7", "mallory", ""), http.StatusForbidden, ErrForbidden)
	wantRefusal(t, serve(h, http.MethodGet, "/api/attachments/10", owner, ""), http.StatusNotFound, ErrNoAttachment)
	wantRefusal(t, serve(h, http.MethodGet, "/api/attachments/x", owner, ""), http.StatusBadRequest, ErrBadAttachmentID)
	wantRefusal(t, serve(h, http.MethodPost, "/api/attachments/7", owner, ""), http.StatusMethodNotAllowed,
		ErrMethodNotAllowed)
	s.Fail = map[string]error{"AttachmentContent": errors.New("down")}
	wantRefusal(t, serve(h, http.MethodGet, "/api/attachments/7", owner, ""), http.StatusServiceUnavailable, ErrUnavailable)
	off := New(Config{Store: s, Owner: owner}).Handler()
	wantRefusal(t, serve(off, http.MethodGet, "/api/attachments/7", owner, ""), http.StatusNotFound, ErrNoAttachment)
}
