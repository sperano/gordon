package mcp

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/sperano/gordon/internal/store"
)

// pngHeader is the signature that makes content sniff as a PNG.
const pngHeader = "\x89PNG\r\n\x1a\n"

// mockSVG is a small, valid mock.
const mockSVG = `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" width="10" height="10">` +
	`<style>rect{fill:#222}</style><rect width="10" height="10"/><use href="#r"/></svg>`

// storedImage is one StoreTaskUpload call.
type storedImage struct {
	task               int64
	name, mime, author string
	content            []byte
}

// fakeImages records the images stored and answers upload 41,
// attachment 77, or err.
type fakeImages struct {
	stored []storedImage
	err    error
}

func (f *fakeImages) StoreTaskUpload(_ context.Context, task int64, name, contentType, author string,
	content []byte) (store.Upload, store.StoredAttachment, error) {
	if f.err != nil {
		return store.Upload{}, store.StoredAttachment{}, f.err
	}
	f.stored = append(f.stored, storedImage{task, name, contentType, author, content})
	return store.Upload{ID: 41, FileName: name, ContentType: contentType, Bytes: int64(len(content)), Author: author},
		store.StoredAttachment{ID: 77, UploadID: 41, FileName: name}, nil
}

// withImages gives f's server an image store.
func withImages(f *fixture) *fakeImages {
	images := &fakeImages{}
	f.server.reads.Images = images
	return images
}

// svgArgs are attach_image's arguments for name and markup.
func svgArgs(name, markup string) string {
	return fmt.Sprintf(`{"name":%q,"svg":%q}`, name, markup)
}

func dataArgs(name, mime string, content []byte) string {
	return fmt.Sprintf(`{"name":%q,"mime":%q,"data":%q}`, name, mime, base64.StdEncoding.EncodeToString(content))
}

// TestAttachImageAnswersTheMarkdownReference: an SVG is stored on the
// token's own task, by its agent, and the answer names the upload with
// the reference the web app shows.
func TestAttachImageAnswersTheMarkdownReference(t *testing.T) {
	f := newFixture(t)
	images := withImages(f)
	r := f.call(ToolAttachImage, svgArgs("header-mock.svg", mockSVG))
	want := `{"task_id":7,"upload_id":41,"attachment_id":77,"name":"header-mock.svg","mime":"image/svg+xml",` +
		`"size":` + fmt.Sprint(len(mockSVG)) + `,"markdown":"![header-mock.svg](/api/uploads/41)"}`
	if r.IsError || string(r.StructuredContent) != want {
		t.Fatalf("%s\nwant %s", r.StructuredContent, want)
	}
	if len(images.stored) != 1 {
		t.Fatalf("stored %+v", images.stored)
	}
	got := images.stored[0]
	if got.task != ownTask || got.name != "header-mock.svg" || got.mime != "image/svg+xml" || got.author != "claude-opus" ||
		string(got.content) != mockSVG {
		t.Fatalf("stored %+v", got)
	}
	checkLastObserved(t, f, ToolAttachImage, ResultOK)
}

// TestAttachImageDecodesRasterData: a PNG, a JPEG and a WebP in base64
// are stored decoded, under their type; the name loses its directory.
func TestAttachImageDecodesRasterData(t *testing.T) {
	for mime, content := range map[string][]byte{
		"image/png":  []byte(pngHeader + "rest"),
		"image/jpeg": []byte("\xff\xd8\xff\xe0rest"),
		"image/webp": []byte("RIFF\x10\x00\x00\x00WEBPVP8 rest"),
	} {
		f := newFixture(t)
		images := withImages(f)
		r := f.call(ToolAttachImage, dataArgs("../shots/mock.img", mime, content))
		if r.IsError || len(images.stored) != 1 {
			t.Fatalf("%s: %+v, stored %+v", mime, r, images.stored)
		}
		if got := images.stored[0]; got.name != "mock.img" || got.mime != mime || string(got.content) != string(content) {
			t.Errorf("%s: stored %+v", mime, got)
		}
	}
}

// TestAttachImageEscapesTheAltText: a name's characters that would end
// the alt text or open inline Markdown are dropped or escaped.
func TestAttachImageEscapesTheAltText(t *testing.T) {
	if got, want := imageMarkdown("a_b*[1]`~\\.svg", 41), `![a\_b\* 1 \`+"`"+`\~\\.svg](/api/uploads/41)`; got != want {
		t.Fatalf("%s, want %s", got, want)
	}
}

// TestAttachImageRefusesItsArguments: a refused type, content that is
// not the declared type, both or neither content, a bad name and a
// task_id store nothing.
func TestAttachImageRefusesItsArguments(t *testing.T) {
	f := newFixture(t)
	images := withImages(f)
	for name, c := range map[string]struct{ args, want string }{
		"gif": {dataArgs("a.gif", "image/gif", []byte("GIF89a")),
			"mime must be one of image/png, image/jpeg, image/svg+xml, image/webp"},
		"no mime":      {`{"name":"a.png","data":"aGk="}`, "mime must be one of image/png, image/jpeg, image/svg+xml, image/webp"},
		"both":         {`{"name":"a.svg","svg":"<svg/>","data":"aGk=","mime":"image/png"}`, "pass exactly one of data and svg"},
		"neither":      {`{"name":"a.svg"}`, "pass exactly one of data and svg"},
		"svg as png":   {`{"name":"a.svg","svg":"<svg/>","mime":"image/png"}`, "svg is image/svg+xml, not image/png"},
		"not base64":   {`{"name":"a.png","mime":"image/png","data":"!!"}`, "data must be base64 (standard alphabet, padded)"},
		"empty":        {`{"name":"a.svg","svg":""}`, "the image is empty"},
		"control name": {`{"name":"a\u0001.svg","svg":"<svg/>"}`, "name must be a file name of 1 to 255 bytes, no control character"},
		"dir only":     {svgArgs("shots/", "<svg/>"), "name must be a file name of 1 to 255 bytes, no control character"},
		"long name": {svgArgs(strings.Repeat("a", store.MaxUploadNameBytes+1), "<svg/>"),
			"name must be a file name of 1 to 255 bytes, no control character"},
		"task_id": {`{"task_id":9,"name":"a.svg","svg":"<svg/>"}`, `invalid arguments: json: unknown field "task_id"`},
	} {
		a := f.rpc("tools/call", `{"name":"attach_image","arguments":`+c.args+`}`)
		if a.Error == nil || a.Error.Code != codeInvalidParams || a.Error.Message != c.want {
			t.Errorf("%s: %+v, want invalid params %q", name, a.Error, c.want)
		}
	}
	for name, c := range map[string]struct{ args, want string }{
		"html as png": {dataArgs("a.png", "image/png", []byte("<html>")),
			"data is not image/png (its bytes read as text/html; charset=utf-8)"},
		"png as jpeg": {dataArgs("a.jpg", "image/jpeg", []byte(pngHeader)), "data is not image/jpeg (its bytes read as image/png)"},
	} {
		if msg := f.callError(ToolAttachImage, c.args); msg != c.want {
			t.Errorf("%s: %q, want %q", name, msg, c.want)
		}
		checkLastObserved(t, f, ToolAttachImage, ResultInvalid)
	}
	if len(images.stored) != 0 {
		t.Fatalf("stored %+v", images.stored)
	}
}

// TestAttachImageRefusesUnsafeSVG: markup that is no single SVG
// document, or could run script or load anything, is refused.
func TestAttachImageRefusesUnsafeSVG(t *testing.T) {
	f := newFixture(t)
	images := withImages(f)
	for name, c := range map[string]struct{ markup, want string }{
		"script":        {`<svg><script>alert(1)</script></svg>`, "svg refused: no script element"},
		"foreignObject": {`<svg><foreignObject/></svg>`, "svg refused: no foreignObject element"},
		"onload":        {`<svg onload="alert(1)"/>`, "svg refused: no event attribute onload"},
		"external href": {`<svg><image href="https://x.test/a.png"/></svg>`,
			"svg refused: an href must be a #fragment or a data:image/ URL"},
		"javascript xlink": {`<svg xmlns:xlink="http://www.w3.org/1999/xlink"><a xlink:href="javascript:x"/></svg>`,
			"svg refused: an href must be a #fragment or a data:image/ URL"},
		"doctype":        {`<!DOCTYPE svg [<!ENTITY x "y">]><svg/>`, "svg refused: no DOCTYPE or other directive"},
		"stylesheet":     {`<?xml-stylesheet href="x.css"?><svg/>`, `svg refused: no processing instruction "xml-stylesheet"`},
		"html root":      {`<html/>`, "svg refused: the document's one root element must be svg"},
		"two roots":      {`<svg/><svg/>`, "svg refused: the document's one root element must be svg"},
		"no element":     {`plain text`, "svg refused: no svg element"},
		"not xml":        {`<svg>`, "svg refused: not XML: XML syntax error on line 1: unexpected EOF"},
		"iframe":         {`<svg><iframe/></svg>`, "svg refused: no iframe element"},
		"embed":          {`<svg><embed/></svg>`, "svg refused: no embed element"},
		"object":         {`<svg><object/></svg>`, "svg refused: no object element"},
		"uppercase name": {`<svg><SCRIPT/></svg>`, "svg refused: no SCRIPT element"},
	} {
		if msg := f.callError(ToolAttachImage, svgArgs("a.svg", c.markup)); msg != c.want {
			t.Errorf("%s: %q, want %q", name, msg, c.want)
		}
	}
	if len(images.stored) != 0 {
		t.Fatalf("stored %+v", images.stored)
	}
}

// TestAttachImageRefusesAnOversizedImage: an image over the upload cap,
// in base64 or as SVG markup, is refused before it is decoded or stored,
// with its own size whatever its padding; one at the cap is stored, its
// call's body (over maxBody) read through the handler.
func TestAttachImageRefusesAnOversizedImage(t *testing.T) {
	f := newFixture(t)
	images := withImages(f)
	big := make([]byte, store.MaxUploadBytes+3)
	copy(big, pngHeader)
	for _, size := range []int{store.MaxUploadBytes + 1, store.MaxUploadBytes + 2, store.MaxUploadBytes + 3} {
		want := fmt.Sprintf("the image is %d bytes, over the %d byte limit", size, store.MaxUploadBytes)
		if msg := f.callError(ToolAttachImage, dataArgs("a.png", "image/png", big[:size])); msg != want {
			t.Errorf("png of %d bytes: %q, want %q", size, msg, want)
		}
	}
	// Far over the cap, past the body limit too, and not even base64:
	// refused on its length alone, without decoding it.
	huge := strings.Repeat("A", 2*store.MaxUploadBytes) + "!"
	wantHuge := fmt.Sprintf("the image is %d bytes, over the %d byte limit",
		base64.StdEncoding.DecodedLen(len(huge)), store.MaxUploadBytes)
	args := imageArgs{Name: "a.png", Mime: "image/png", Data: &huge}
	if _, _, err := args.content(); err == nil || err.Error() != wantHuge {
		t.Errorf("huge data: %v, want %q", err, wantHuge)
	}
	want := fmt.Sprintf("the image is %d bytes, over the %d byte limit", store.MaxUploadBytes+1, store.MaxUploadBytes)
	markup := "<svg>" + strings.Repeat(" ", store.MaxUploadBytes-len("<svg></svg>")+1) + "</svg>"
	if msg := f.callError(ToolAttachImage, svgArgs("a.svg", markup)); msg != want {
		t.Errorf("svg: %q, want %q", msg, want)
	}
	if len(images.stored) != 0 {
		t.Fatalf("stored %d images", len(images.stored))
	}
	exact := big[:store.MaxUploadBytes]
	if r := f.call(ToolAttachImage, dataArgs("a.png", "image/png", exact)); r.IsError || len(images.stored) != 1 {
		t.Fatalf("an image at the cap: %+v", r.Content)
	}
}

// mimeLineLength is the line length of MIME's wrapped base64 (RFC 2045).
const mimeLineLength = 76

// wrapped is content's base64 in CRLF-ended lines of mimeLineLength,
// the last line, padding included, ended too.
func wrapped(content []byte) string {
	encoded := base64.StdEncoding.EncodeToString(content)
	var b strings.Builder
	for len(encoded) > 0 {
		n := min(mimeLineLength, len(encoded))
		b.WriteString(encoded[:n] + "\r\n")
		encoded = encoded[n:]
	}
	return b.String()
}

// TestAttachImageMeasuresWrappedBase64: line breaks, which the decoder
// skips, are not counted: wrapped data at the cap is decoded whole, and
// one over it is refused with its own size.
func TestAttachImageMeasuresWrappedBase64(t *testing.T) {
	big := make([]byte, store.MaxUploadBytes+1)
	copy(big, pngHeader)
	exact := wrapped(big[:store.MaxUploadBytes])
	args := imageArgs{Name: "a.png", Mime: "image/png", Data: &exact}
	if _, content, err := args.content(); err != nil || len(content) != store.MaxUploadBytes {
		t.Fatalf("wrapped image at the cap: %d bytes, %v", len(content), err)
	}
	over := wrapped(big)
	args.Data = &over
	want := fmt.Sprintf("the image is %d bytes, over the %d byte limit", store.MaxUploadBytes+1, store.MaxUploadBytes)
	if _, _, err := args.content(); err == nil || err.Error() != want {
		t.Errorf("wrapped image over the cap: %v, want %q", err, want)
	}
}

// TestAttachImageStoresOnTheTokensOwnTask: another task's token stores
// the image on that task, by its agent, never on the first task.
func TestAttachImageStoresOnTheTokensOwnTask(t *testing.T) {
	f := newFixture(t)
	images := withImages(f)
	f.token = keyring(t).Mint(9)
	r := f.call(ToolAttachImage, svgArgs("a.svg", "<svg/>"))
	if r.IsError || len(images.stored) != 1 || images.stored[0].task != 9 || images.stored[0].author != "codex" {
		t.Fatalf("%+v, stored %+v", r.Content, images.stored)
	}
	if !strings.Contains(string(r.StructuredContent), `"task_id":9,`) {
		t.Fatalf("answer %s names another task", r.StructuredContent)
	}
}

// TestAttachImageAsAnAsk: an ask token stores on the asked task, by the
// ask's agent, or by the task's when its token names none.
func TestAttachImageAsAnAsk(t *testing.T) {
	for agent, want := range map[string]string{"claude-sonnet": "claude-sonnet", "": "claude-opus"} {
		f := newFixture(t)
		images := withImages(f)
		f.token = keyring(t).MintAsk(ownTask)
		if agent != "" {
			token, err := keyring(t).MintAskAs(ownTask, agent)
			if err != nil {
				t.Fatal(err)
			}
			f.token = token
		}
		if r := f.call(ToolAttachImage, svgArgs("a.svg", "<svg/>")); r.IsError || len(images.stored) != 1 ||
			images.stored[0].task != ownTask || images.stored[0].author != want {
			t.Errorf("ask %q: %+v, stored %+v", agent, r.Content, images.stored)
		}
	}
}

// TestAttachImageStoreRefusals: an archived task, a task without a row,
// a failed store and no store answer why, and the task's agent falls
// back to "agent".
func TestAttachImageStoreRefusals(t *testing.T) {
	f := newFixture(t)
	if msg := f.callError(ToolAttachImage, svgArgs("a.svg", "<svg/>")); msg != "images unavailable, retry later" {
		t.Errorf("no store: %q", msg)
	}
	checkLastObserved(t, f, ToolAttachImage, ResultUnavailable)
	images := withImages(f)
	for name, c := range map[string]struct {
		err          error
		want, result string
	}{
		"archived": {fmt.Errorf("task 7: %w", store.ErrUploadArchived), "task 7 is archived: it takes no image", ResultRefused},
		"no row": {fmt.Errorf("task 7: %w", store.ErrUploadTask),
			"your task has no Gordon row yet: the task sync adds it within minutes", ResultNotFound},
		"bad":  {fmt.Errorf("%w: file name must be 1 to 255 bytes", store.ErrBadUpload), "bad upload: file name must be 1 to 255 bytes", ResultInvalid},
		"down": {errors.New("connection refused"), "image store unavailable, retry later", ResultUnavailable},
	} {
		images.err = c.err
		if msg := f.callError(ToolAttachImage, svgArgs("a.svg", "<svg/>")); msg != c.want {
			t.Errorf("%s: %q, want %q", name, msg, c.want)
		}
		checkLastObserved(t, f, ToolAttachImage, c.result)
	}
	if got := imageAuthor(context.Background(), store.TaskRow{}); got != "agent" {
		t.Errorf("author without an agent %q", got)
	}
}

// TestAttachImageAsAWorkstationAgent: a workstation agent stores on the
// task its required task_id names, and is refused without one.
func TestAttachImageAsAWorkstationAgent(t *testing.T) {
	f, _ := workstationFixture(t)
	images := withImages(f)
	r := f.call(ToolAttachImage, `{"task_id":9,"name":"a.svg","svg":"<svg/>"}`)
	if r.IsError || len(images.stored) != 1 || images.stored[0].task != 9 {
		t.Fatalf("%+v, stored %+v", r.Content, images.stored)
	}
	a := f.rpc("tools/call", `{"name":"attach_image","arguments":{"name":"a.svg","svg":"<svg/>"}}`)
	if want := "task_id is required: the Gordon id of the task the tool acts on"; a.Error == nil || a.Error.Message != want {
		t.Fatalf("without task_id: %+v, want %q", a.Error, want)
	}
}
