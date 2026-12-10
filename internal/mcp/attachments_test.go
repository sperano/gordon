package mcp

import (
	"encoding/base64"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/store"
)

var created = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// withAttachments gives the own task (Gordon 7) four attachments: three
// stored (one imported from Vikunja attachment 103) and one the import
// could not store; and the other task 10 one.
func withAttachments(f *fixture) {
	f.store.attachments = map[int64][]store.StoredAttachment{
		7: {
			{ID: 3, VikunjaID: 103, FileName: "shot.png", ContentType: "image/png", Size: 4, CreatedAt: created, Bytes: 4},
			{ID: 4, FileName: "notes.md", ContentType: "text/markdown; charset=utf-8", Size: 6, CreatedAt: created, Bytes: 6},
			{ID: 5, FileName: "dump.bin", Size: 3, CreatedAt: created, Bytes: 3},
			{ID: 6, VikunjaID: 106, FileName: "huge.iso", Size: 1 << 30, CreatedAt: created, Missing: store.MissingTooLarge},
		},
		10: {{ID: 8, FileName: "secret.txt", ContentType: "text/plain", Size: 6, CreatedAt: created, Bytes: 6}},
	}
	f.store.contents = map[int64][]byte{3: []byte("\x89PNG"), 4: []byte("# Plan"), 5: {0, 1, 2}, 8: []byte("secret")}
}

func TestListAttachments(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	r := f.call(ToolListAttachments, `{}`)
	want := `{"task_id":7,"attachments":[` +
		`{"id":3,"vikunja_id":103,"name":"shot.png","mime":"image/png","size":4,"created":"2026-12-01T10:00:00Z"},` +
		`{"id":4,"name":"notes.md","mime":"text/markdown; charset=utf-8","size":6,"created":"2026-12-01T10:00:00Z"},` +
		`{"id":5,"name":"dump.bin","mime":"","size":3,"created":"2026-12-01T10:00:00Z"},` +
		`{"id":6,"vikunja_id":106,"name":"huge.iso","mime":"","size":1073741824,"created":"2026-12-01T10:00:00Z",` +
		`"missing":"too_large"}]}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
	f.store.attErr = errors.New("connection refused")
	if msg := f.callError(ToolListAttachments, `{}`); msg != "attachments unavailable, retry later" {
		t.Fatalf("%q", msg)
	}
}

// TestListAttachmentsNeedsNoVikunja: the list is Gordon's: a Vikunja
// that fails every read changes nothing.
func TestListAttachmentsNeedsNoVikunja(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	f.vikunja.err = errors.New("vikunja down")
	if r := f.call(ToolListAttachments, `{}`); r.IsError {
		t.Fatalf("%+v", r)
	}
	if r := f.call(ToolGetAttachment, `{"attachment_id":4}`); r.IsError {
		t.Fatalf("%+v", r)
	}
}

func TestGetAttachmentImage(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	r := f.call(ToolGetAttachment, `{"attachment_id":3}`)
	want := []map[string]any{
		{"type": "text", "text": `{"id":3,"vikunja_id":103,"name":"shot.png","mime":"image/png","size":4,"created":"2026-12-01T10:00:00Z"}`},
		{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString([]byte("\x89PNG"))},
	}
	if r.IsError || !reflect.DeepEqual(r.Content, want) {
		t.Fatalf("%+v", r.Content)
	}
}

func TestGetAttachmentText(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	r := f.call(ToolGetAttachment, `{"attachment_id":4}`)
	if r.IsError || len(r.Content) != 2 || !reflect.DeepEqual(r.Content[1], map[string]any{"type": "text", "text": "# Plan"}) ||
		r.Content[0]["text"] != `{"id":4,"name":"notes.md","mime":"text/markdown","size":6,"created":"2026-12-01T10:00:00Z"}` {
		t.Fatalf("%+v", r.Content)
	}
}

func TestGetAttachmentSVGIsText(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	f.store.attachments[7][0].ContentType = "image/svg+xml"
	f.store.contents[3] = []byte("<svg/>")
	r := f.call(ToolGetAttachment, `{"attachment_id":3}`)
	if r.IsError || len(r.Content) != 2 || !reflect.DeepEqual(r.Content[1], map[string]any{"type": "text", "text": "<svg/>"}) {
		t.Fatalf("%+v", r.Content)
	}
}

func TestGetAttachmentBinaryIsABlob(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	f.store.attachments[7][2].ContentType = "application/zip"
	r := f.call(ToolGetAttachment, `{"attachment_id":5}`)
	want := map[string]any{"type": "resource", "resource": map[string]any{"uri": "gordon://tasks/7/attachments/5",
		"mimeType": "application/zip", "blob": base64.StdEncoding.EncodeToString([]byte{0, 1, 2})}}
	if r.IsError || len(r.Content) != 2 || !reflect.DeepEqual(r.Content[1], want) {
		t.Fatalf("%+v", r.Content)
	}
}

func TestGetAttachmentTextThatIsNotUTF8IsABlob(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	f.store.contents[4] = []byte{0xff, 0xfe}
	r := f.call(ToolGetAttachment, `{"attachment_id":4}`)
	if r.IsError || len(r.Content) != 2 || r.Content[1]["type"] != "resource" {
		t.Fatalf("%+v", r.Content)
	}
}

// TestGetAttachmentNotOnTheTask: another task's attachment and a Vikunja
// attachment id are not found, and no content is read.
func TestGetAttachmentNotOnTheTask(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	for _, id := range []string{"8", "103"} {
		if msg := f.callError(ToolGetAttachment, `{"attachment_id":`+id+`}`); msg != "task 7 has no attachment "+id {
			t.Fatalf("%s: %q", id, msg)
		}
	}
	if f.store.contentReads != 0 {
		t.Fatalf("content read %d times", f.store.contentReads)
	}
	if !reflect.DeepEqual(f.observed, []string{"get_attachment/not_found", "get_attachment/not_found"}) {
		t.Fatalf("observed %v", f.observed)
	}
}

// TestGetAttachmentWithoutContent: an attachment the import could not
// store is not found, with why, and no content is read.
func TestGetAttachmentWithoutContent(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":6}`); msg != "attachment 6 has no stored content: too_large" ||
		f.store.contentReads != 0 {
		t.Fatalf("%q, content read %d times", msg, f.store.contentReads)
	}
}

func TestGetAttachmentOverTheLimit(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	f.store.attachments[7][0].Bytes = MaxAttachmentBytes + 1
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "attachment 3 is 4194305 bytes, over the 4194304 byte limit" ||
		f.store.contentReads != 0 {
		t.Fatalf("%q, content read %d times", msg, f.store.contentReads)
	}
	// Content longer than its row says is cut at the cap: Invalid.
	f.store.attachments[7][0].Bytes = 4
	f.store.contents[3] = make([]byte, MaxAttachmentBytes+1)
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "attachment 3 is over the 4194304 byte limit" {
		t.Fatalf("%q", msg)
	}
	// Exactly the cap, row and content, is served.
	f.store.attachments[7][0].Bytes = MaxAttachmentBytes
	f.store.contents[3] = make([]byte, MaxAttachmentBytes)
	if r := f.call(ToolGetAttachment, `{"attachment_id":3}`); r.IsError {
		t.Fatalf("%+v", r)
	}
}

// TestGetAttachmentReadFailures: a listing or content read that fails is
// unavailable; content gone between the listing and its read is not
// found.
func TestGetAttachmentReadFailures(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	f.store.contentErr = errors.New("connection refused")
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "attachment unavailable, retry later" {
		t.Fatalf("%q", msg)
	}
	f.store.contentErr = store.ErrNoAttachment
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "task 7 has no attachment 3" {
		t.Fatalf("%q", msg)
	}
	f.store.contentErr, f.store.attErr = nil, errors.New("connection refused")
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "attachments unavailable, retry later" {
		t.Fatalf("%q", msg)
	}
	want := []string{"get_attachment/unavailable", "get_attachment/not_found", "get_attachment/unavailable"}
	if !reflect.DeepEqual(f.observed, want) {
		t.Fatalf("observed %v", f.observed)
	}
}

func TestMediaType(t *testing.T) {
	for recorded, want := range map[string]string{
		"image/png":                    "image/png",
		"Text/Markdown; charset=utf-8": "text/markdown",
		"not a type;;":                 "application/octet-stream",
		"":                             "application/octet-stream",
	} {
		if got := mediaType(recorded); got != want {
			t.Errorf("mediaType(%q) = %q, want %q", recorded, got, want)
		}
	}
}

func TestIsText(t *testing.T) {
	for typ, want := range map[string]bool{"text/plain": true, "application/json": true, "application/ld+json": true,
		"image/svg+xml": true, "application/yaml": true, "application/pdf": false, "application/octet-stream": false} {
		if got := isText(typ); got != want {
			t.Errorf("isText(%q) = %v", typ, got)
		}
	}
}
