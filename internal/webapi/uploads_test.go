package webapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/graph/graphtest"
	"github.com/sperano/gordon/internal/store"
)

// fakeUploads records the uploads it stores, numbering them from 41.
type fakeUploads struct {
	stored []fakeUpload
	err    error
}

type fakeUpload struct {
	name, contentType, author, content string
}

func (f *fakeUploads) StoreUpload(_ context.Context, name, contentType, author string, content []byte) (store.Upload, error) {
	if f.err != nil {
		return store.Upload{}, f.err
	}
	f.stored = append(f.stored, fakeUpload{name, contentType, author, string(content)})
	return store.Upload{ID: int64(40 + len(f.stored)), FileName: name, ContentType: contentType,
		Bytes: int64(len(content))}, nil
}

// postUpload posts body as owner, with the content type and file name
// header (none when "").
func postUpload(h http.Handler, method, contentType, name string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, PathUploads, bytes.NewReader(body))
	req.Header.Set(OwnerHeader, owner)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if name != "" {
		req.Header.Set(FileNameHeader, name)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func uploadAPI(u *fakeUploads) http.Handler {
	return New(Config{Store: &graphtest.Store{}, Uploads: u, Owner: owner}).Handler()
}

func TestUploadStoresTheBody(t *testing.T) {
	u := &fakeUploads{}
	rec := postUpload(uploadAPI(u), http.MethodPost, "image/png", "dir%2FScreen%20Shot%20%C3%A9.png", []byte("png"))
	if rec.Code != http.StatusCreated ||
		strings.TrimSpace(rec.Body.String()) != `{"id":"41","fileName":"Screen Shot é.png","size":3}` {
		t.Fatalf("answer %d %q", rec.Code, rec.Body.String())
	}
	if want := []fakeUpload{{"Screen Shot é.png", "image/png", owner, "png"}}; fmt.Sprint(u.stored) != fmt.Sprint(want) {
		t.Fatalf("stored %v, want %v", u.stored, want)
	}
	for k, want := range map[string]string{"Content-Type": "application/json", "Cache-Control": "no-store"} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestUploadContentType(t *testing.T) {
	for header, want := range map[string]string{
		"":                       octetStream,
		"not a type":             octetStream,
		"Image/PNG":              "image/png",
		"text/plain; charset=x":  "text/plain; charset=x",
		"application/x-unknown":  "application/x-unknown",
		"image/jpeg; q=\"a b\"":  `image/jpeg; q="a b"`,
		"text/plain; =broken; x": octetStream,
	} {
		u := &fakeUploads{}
		rec := postUpload(uploadAPI(u), http.MethodPost, header, "a.png", []byte("x"))
		if rec.Code != http.StatusCreated || len(u.stored) != 1 || u.stored[0].contentType != want {
			t.Errorf("Content-Type %q: %d, stored %v; want %q", header, rec.Code, u.stored, want)
		}
	}
}

func TestUploadRefusals(t *testing.T) {
	u := &fakeUploads{}
	h := uploadAPI(u)
	for name, header := range map[string]string{"none": "", "empty": "%20", "dot": "a%2F.", "dot dot": "a%2F..",
		"control": "a%0Ab.png", "bad escape": "a%zz", "invalid UTF-8": "%FF.png",
		"too long": strings.Repeat("a", store.MaxUploadNameBytes+1)} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, postUpload(h, http.MethodPost, "image/png", header, []byte("x")), http.StatusBadRequest,
				ErrBadFileName)
		})
	}
	wantRefusal(t, postUpload(h, http.MethodPost, "image/png", "a.png", nil), http.StatusBadRequest, ErrEmptyUpload)
	wantRefusal(t, postUpload(h, http.MethodPost, "image/png", "a.png", make([]byte, store.MaxUploadBytes+1)),
		http.StatusRequestEntityTooLarge, ErrTooLarge)
	wantRefusal(t, postUpload(h, http.MethodGet, "", "a.png", nil), http.StatusMethodNotAllowed, ErrMethodNotAllowed)
	if len(u.stored) != 0 {
		t.Fatalf("stored %v", u.stored)
	}
	off := New(Config{Store: &graphtest.Store{}, Owner: owner}).Handler()
	wantRefusal(t, postUpload(off, http.MethodPost, "image/png", "a.png", []byte("x")), http.StatusNotFound, ErrNotFound)
	wantRefusal(t, serve(h, http.MethodPost, PathUploads, "mallory", "x"), http.StatusForbidden, ErrForbidden)
}

// TestUploadWithoutLengthIsCut: a body sent without a length is cut at
// the cap.
func TestUploadWithoutLengthIsCut(t *testing.T) {
	u := &fakeUploads{}
	req := httptest.NewRequest(http.MethodPost, PathUploads, bytes.NewReader(make([]byte, store.MaxUploadBytes+1)))
	req.ContentLength = -1
	req.Header.Set(OwnerHeader, owner)
	req.Header.Set(FileNameHeader, "a.png")
	rec := httptest.NewRecorder()
	uploadAPI(u).ServeHTTP(rec, req)
	wantRefusal(t, rec, http.StatusRequestEntityTooLarge, ErrTooLarge)
	if len(u.stored) != 0 {
		t.Fatalf("stored %v", u.stored)
	}
}

func TestUploadStoreFailures(t *testing.T) {
	u := &fakeUploads{err: errors.New("db down: postgres://secret")}
	wantRefusal(t, postUpload(uploadAPI(u), http.MethodPost, "image/png", "a.png", []byte("x")),
		http.StatusServiceUnavailable, ErrUnavailable)
	u.err = fmt.Errorf("%w: content must be 1 to 2 bytes", store.ErrBadUpload)
	wantRefusal(t, postUpload(uploadAPI(u), http.MethodPost, "image/png", "a.png", []byte("x")),
		http.StatusBadRequest, u.err.Error())
}

// TestUploadReleasesItsSlot: uploads posted one after another, more than
// the uploads in flight, are all stored.
func TestUploadReleasesItsSlot(t *testing.T) {
	u := &fakeUploads{}
	h := uploadAPI(u)
	for i := range maxUploadsInFlight + 1 {
		if rec := postUpload(h, http.MethodPost, "image/png", "a.png", []byte("x")); rec.Code != http.StatusCreated {
			t.Fatalf("upload %d: %d %q", i, rec.Code, rec.Body.String())
		}
	}
	if len(u.stored) != maxUploadsInFlight+1 {
		t.Fatalf("stored %d, want %d", len(u.stored), maxUploadsInFlight+1)
	}
}

// TestUploadsAreBounded: an upload past the uploads in flight is refused
// busy.
func TestUploadsAreBounded(t *testing.T) {
	u := &fakeUploads{}
	a := New(Config{Store: &graphtest.Store{}, Uploads: u, Owner: owner})
	for range maxUploadsInFlight {
		a.uploadSlots <- struct{}{}
	}
	wantRefusal(t, postUpload(a.Handler(), http.MethodPost, "image/png", "a.png", []byte("x")),
		http.StatusServiceUnavailable, ErrBusy)
}
