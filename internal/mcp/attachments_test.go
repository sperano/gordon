package mcp

import (
	"encoding/base64"
	"reflect"
	"testing"
	"time"

	"github.com/sperano/gordon/internal/upstream"
)

var created = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// withAttachments gives the own task three attachments and their bytes.
func withAttachments(f *fixture) {
	f.vikunja.attachments = map[int64][]upstream.Attachment{ownTask: {
		{ID: 3, Name: "shot.png", Mime: "image/png", Size: 4, Created: created},
		{ID: 4, Name: "notes.md", Mime: "text/markdown; charset=utf-8", Size: 6, Created: created},
		{ID: 5, Name: "dump.bin", Mime: "", Size: 3, Created: created},
	}}
	f.vikunja.contents = map[int64][]byte{3: []byte("\x89PNG"), 4: []byte("# Plan"), 5: {0, 1, 2}}
}

func TestListAttachments(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	r := f.call(ToolListAttachments, `{}`)
	want := `{"task_id":7,"attachments":[` +
		`{"id":3,"name":"shot.png","mime":"image/png","size":4,"created":"2026-12-01T10:00:00Z"},` +
		`{"id":4,"name":"notes.md","mime":"text/markdown; charset=utf-8","size":6,"created":"2026-12-01T10:00:00Z"},` +
		`{"id":5,"name":"dump.bin","mime":"","size":3,"created":"2026-12-01T10:00:00Z"}]}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
	f.vikunja.err = &upstream.Error{Class: upstream.Unauthorized}
	if msg := f.callError(ToolListAttachments, `{}`); msg != "attachments unavailable, retry later" {
		t.Fatalf("%q", msg)
	}
}

func TestGetAttachmentImage(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	r := f.call(ToolGetAttachment, `{"attachment_id":3}`)
	want := []map[string]any{
		{"type": "text", "text": `{"id":3,"name":"shot.png","mime":"image/png","size":4,"created":"2026-12-01T10:00:00Z"}`},
		{"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString([]byte("\x89PNG"))},
	}
	if r.IsError || !reflect.DeepEqual(r.Content, want) || f.vikunja.budget != MaxAttachmentBytes {
		t.Fatalf("%+v, budget %d", r.Content, f.vikunja.budget)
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
	f.vikunja.attachments[ownTask][0].Mime = "image/svg+xml"
	f.vikunja.contents[3] = []byte("<svg/>")
	r := f.call(ToolGetAttachment, `{"attachment_id":3}`)
	if r.IsError || len(r.Content) != 2 || !reflect.DeepEqual(r.Content[1], map[string]any{"type": "text", "text": "<svg/>"}) {
		t.Fatalf("%+v", r.Content)
	}
}

func TestGetAttachmentBinaryIsABlob(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	f.vikunja.served = "application/zip"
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
	f.vikunja.contents[4] = []byte{0xff, 0xfe}
	r := f.call(ToolGetAttachment, `{"attachment_id":4}`)
	if r.IsError || len(r.Content) != 2 || r.Content[1]["type"] != "resource" {
		t.Fatalf("%+v", r.Content)
	}
}

func TestGetAttachmentNotOnTheTask(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	// 6 is on no task the fake lists; Vikunja is never asked for it.
	f.vikunja.contents[6] = []byte("secret")
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":6}`); msg != "task 7 has no attachment 6" || f.vikunja.budget != 0 {
		t.Fatalf("%q, content read %d", msg, f.vikunja.budget)
	}
	if !reflect.DeepEqual(f.observed, []string{"get_attachment/not_found"}) {
		t.Fatalf("observed %v", f.observed)
	}
}

func TestGetAttachmentOverTheLimit(t *testing.T) {
	f := newFixture(t)
	withAttachments(f)
	f.vikunja.attachments[ownTask][0].Size = MaxAttachmentBytes + 1
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "attachment 3 is 4194305 bytes, over the 4194304 byte limit" ||
		f.vikunja.budget != 0 {
		t.Fatalf("%q, content read %d", msg, f.vikunja.budget)
	}
	// A file larger than Vikunja listed it is cut at the cap: Invalid.
	f.vikunja.attachments[ownTask][0].Size = 4
	f.vikunja.contentErr = &upstream.Error{Class: upstream.Invalid, Err: upstream.ErrTooLarge}
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "attachment 3 is over the 4194304 byte limit" {
		t.Fatalf("%q", msg)
	}
	// Another Invalid read (a Vikunja 400) is no size refusal.
	f.vikunja.contentErr = &upstream.Error{Class: upstream.Invalid}
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "attachment unavailable, retry later" {
		t.Fatalf("%q", msg)
	}
	f.vikunja.contentErr = &upstream.Error{Class: upstream.NotFound}
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "attachment not found in Vikunja" {
		t.Fatalf("%q", msg)
	}
	f.vikunja.contentErr, f.vikunja.err = nil, &upstream.Error{Class: upstream.Unavailable}
	if msg := f.callError(ToolGetAttachment, `{"attachment_id":3}`); msg != "attachments unavailable, retry later" {
		t.Fatalf("%q", msg)
	}
	want := []string{"get_attachment/invalid", "get_attachment/invalid", "get_attachment/unavailable",
		"get_attachment/not_found", "get_attachment/unavailable"}
	if !reflect.DeepEqual(f.observed, want) {
		t.Fatalf("observed %v", f.observed)
	}
}

func TestMediaType(t *testing.T) {
	for _, c := range []struct{ recorded, served, want string }{
		{"image/png", "text/plain", "image/png"},
		{"Text/Markdown; charset=utf-8", "", "text/markdown"},
		{"", "application/json; charset=utf-8", "application/json"},
		{"not a type;;", "", "application/octet-stream"},
		{"", "", "application/octet-stream"},
	} {
		if got := mediaType(c.recorded, c.served); got != c.want {
			t.Errorf("mediaType(%q, %q) = %q, want %q", c.recorded, c.served, got, c.want)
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
