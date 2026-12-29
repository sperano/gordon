package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/store"
)

// ToolAttachImage stores an image as an attachment of the token's own
// task and answers the Markdown reference that shows it in the task's
// thread.
const ToolAttachImage = "attach_image"

// The image types attach_image takes.
const (
	mimePNG  = "image/png"
	mimeJPEG = "image/jpeg"
	mimeSVG  = "image/svg+xml"
	mimeWebP = "image/webp"
)

// imageTypes are the types attach_image takes, in its schema's order.
var imageTypes = []string{mimePNG, mimeJPEG, mimeSVG, mimeWebP}

// uploadRoute is where the web app names an upload in Markdown
// (web/src/lib/uploads.ts UPLOAD_PATH): a reference to it shows as the
// image once the task holds the upload's attachment.
const uploadRoute = "/api/uploads/"

// ImageStore stores an agent's image into its task's attachments
// (*store.Store).
type ImageStore interface {
	StoreTaskUpload(ctx context.Context, task int64, name, contentType, author string,
		content []byte) (store.Upload, store.StoredAttachment, error)
}

// mockAdvice is what attach_image's description and the servers'
// instructions tell an agent about mocks.
const mockAdvice = "Whenever an answer, a plan or a pull request proposes a UI change, attach a mock of it " +
	"(attach_image) and put the reference it answers in your reply: an SVG drawn by hand, or a quick HTML " +
	"page screenshotted to PNG with a headless browser when the pod has one; a text mock is only a fallback."

var imageTool = tool{Name: ToolAttachImage, Title: "Attach image",
	Description: fmt.Sprintf("Store a PNG, JPEG, SVG or WebP image (at most %d bytes) as an attachment of your own "+
		"task, at once, and answer the Markdown reference (![name](%s<id>)) that shows it inline in the task's "+
		"thread: put that reference in your reply or comment. Pass SVG markup as svg, any other image base64 in data "+
		"with its mime. An SVG may hold no script, foreignObject, event attribute or external link. ",
		store.MaxUploadBytes, uploadRoute) + mockAdvice,
	InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"name"},
		"properties": map[string]any{
			"name": map[string]any{"type": "string", "minLength": 1, "maxLength": store.MaxUploadNameBytes,
				"description": "File name, shown as the image's alt text (header-mock.svg)."},
			"mime": map[string]any{"type": "string", "enum": imageTypes,
				"description": "The image's type; required with data, image/svg+xml (or omitted) with svg."},
			"data": map[string]any{"type": "string", "description": "The image, base64 (standard alphabet)."},
			"svg":  map[string]any{"type": "string", "description": "SVG markup, instead of data."},
		}},
	Annotations: map[string]any{"readOnlyHint": false, "idempotentHint": false, "openWorldHint": false}}

type imageArgs struct {
	Name string  `json:"name"`
	Mime string  `json:"mime"`
	Data *string `json:"data"`
	SVG  *string `json:"svg"`
}

// Image is attach_image's answer.
type Image struct {
	TaskID       int64  `json:"task_id"`
	UploadID     int64  `json:"upload_id"`
	AttachmentID int64  `json:"attachment_id"`
	Name         string `json:"name"`
	Mime         string `json:"mime"`
	Size         int64  `json:"size"`
	// Markdown is the reference that shows the image in the thread.
	Markdown string `json:"markdown"`
}

// attachImage stores the call's image into the attachments of the
// token's own task and answers its reference. Its content is never
// logged.
func (s *Server) attachImage(ctx context.Context, own int64, raw json.RawMessage) (any, *toolError) {
	var a imageArgs
	if err := decodeArgs(raw, &a); err != nil {
		return nil, err
	}
	name, mimeType, content, err := a.image()
	if err != nil {
		return nil, err
	}
	if s.reads.Images == nil {
		return nil, fail(ResultUnavailable, "images unavailable, retry later")
	}
	t, err := s.target(ctx, own, 0)
	if err != nil {
		return nil, err
	}
	u, at, serr := s.reads.Images.StoreTaskUpload(ctx, t.ID, name, mimeType, imageAuthor(ctx, t.Row), content)
	switch {
	case errors.Is(serr, store.ErrUploadArchived):
		return nil, fail(ResultRefused, "task %d is archived: it takes no image", t.ID)
	case errors.Is(serr, store.ErrUploadTask):
		return nil, fail(ResultNotFound, "your task has no Gordon row yet: the task sync adds it within minutes")
	case errors.Is(serr, store.ErrBadUpload):
		return nil, fail(ResultInvalid, "%s", serr.Error())
	case serr != nil:
		return nil, s.unavailable("image store", serr)
	}
	return structured(Image{TaskID: t.ID, UploadID: u.ID, AttachmentID: at.ID, Name: u.FileName, Mime: mimeType,
		Size: u.Bytes, Markdown: imageMarkdown(u.FileName, u.ID)}), nil
}

// imageAuthor is who an image is stored by: the ask's agent, else the
// task's agent, else "agent".
func imageAuthor(ctx context.Context, row store.TaskRow) string {
	switch {
	case askerOf(ctx) != "":
		return askerOf(ctx)
	case row.Agent != "":
		return row.Agent
	}
	return "agent"
}

// image checks the call's arguments: its file name, type and content.
func (a imageArgs) image() (string, string, []byte, *toolError) {
	name, ok := imageName(a.Name)
	if !ok {
		return "", "", nil, invalid("name must be a file name of 1 to %d bytes, no control character",
			store.MaxUploadNameBytes)
	}
	mimeType, content, err := a.content()
	if err != nil {
		return "", "", nil, err
	}
	if len(content) == 0 {
		return "", "", nil, invalid("the image is empty")
	}
	if err := checkImage(mimeType, content); err != nil {
		return "", "", nil, err
	}
	return name, mimeType, content, nil
}

// content is the image's type and bytes: svg's, or data's decoded.
func (a imageArgs) content() (string, []byte, *toolError) {
	switch {
	case (a.Data == nil) == (a.SVG == nil):
		return "", nil, invalid("pass exactly one of data and svg")
	case a.SVG != nil:
		if a.Mime != "" && a.Mime != mimeSVG {
			return "", nil, invalid("svg is %s, not %s", mimeSVG, a.Mime)
		}
		if len(*a.SVG) > store.MaxUploadBytes {
			return "", nil, tooLarge(len(*a.SVG))
		}
		return mimeSVG, []byte(*a.SVG), nil
	case !slices.Contains(imageTypes, a.Mime):
		return "", nil, invalid("mime must be one of %s", strings.Join(imageTypes, ", "))
	}
	if n := decodedSize(*a.Data); n > store.MaxUploadBytes {
		return "", nil, tooLarge(n)
	}
	content, err := base64.StdEncoding.DecodeString(*a.Data)
	if err != nil {
		return "", nil, invalid("data must be base64 (standard alphabet, padded)")
	}
	return a.Mime, content, nil
}

// maxBase64Padding is the most '=' a padded base64 encoding ends with.
const maxBase64Padding = 2

// decodedSize is the size of data's bytes once decoded, read from its
// length without decoding it: DecodedLen counts the padding as data, and
// the line breaks the decoder skips are not counted at all.
func decodedSize(data string) int {
	encoded := len(data) - strings.Count(data, "\r") - strings.Count(data, "\n")
	n := base64.StdEncoding.DecodedLen(encoded)
	data = strings.TrimRight(data, "\r\n")
	tail := data[max(len(data)-maxBase64Padding, 0):]
	return n - strings.Count(tail, "=")
}

func tooLarge(n int) *toolError {
	return fail(ResultInvalid, "the image is %d bytes, over the %d byte limit", n, store.MaxUploadBytes)
}

// imageName is name without any directory, trimmed: valid UTF-8 of 1 to
// store.MaxUploadNameBytes bytes, no control character, neither "." nor
// "..". The web API's uploads take the same names.
func imageName(name string) (string, bool) {
	name = strings.TrimSpace(name[strings.LastIndexAny(name, `/\`)+1:])
	switch {
	case name == "", name == ".", name == "..", len(name) > store.MaxUploadNameBytes, !utf8.ValidString(name),
		strings.ContainsFunc(name, unicode.IsControl):
		return "", false
	}
	return name, true
}

// checkImage refuses content that is not an image of mimeType: a raster
// whose bytes sniff as another type, or an SVG checkSVG refuses.
func checkImage(mimeType string, content []byte) *toolError {
	if mimeType == mimeSVG {
		if err := checkSVG(content); err != nil {
			return fail(ResultInvalid, "svg refused: %v", err)
		}
		return nil
	}
	if got := http.DetectContentType(content); got != mimeType {
		return fail(ResultInvalid, "data is not %s (its bytes read as %s)", mimeType, got)
	}
	return nil
}

// checkSVG refuses markup that is not one SVG document, or one that could
// run script or load anything when opened: a script or foreignObject
// element, an event (on*) attribute, a link that is no fragment or
// embedded image, a DOCTYPE or a processing instruction but the XML
// declaration.
func checkSVG(content []byte) error {
	if !utf8.Valid(content) {
		return errors.New("not UTF-8")
	}
	dec := xml.NewDecoder(bytes.NewReader(content))
	depth, roots := 0, 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("not XML: %w", err)
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				if roots++; roots > 1 || tok.Name.Local != "svg" {
					return errors.New("the document's one root element must be svg")
				}
			}
			depth++
			if err := checkSVGElement(tok); err != nil {
				return err
			}
		case xml.EndElement:
			depth--
		case xml.Directive:
			return errors.New("no DOCTYPE or other directive")
		case xml.ProcInst:
			if tok.Target != "xml" {
				return fmt.Errorf("no processing instruction %s", strconv.Quote(tok.Target))
			}
		}
	}
	if roots == 0 {
		return errors.New("no svg element")
	}
	return nil
}

// checkSVGElement refuses an element that runs script or embeds another
// document, an event attribute and an external link.
func checkSVGElement(el xml.StartElement) error {
	switch strings.ToLower(el.Name.Local) {
	case "script", "foreignobject", "iframe", "embed", "object":
		return fmt.Errorf("no %s element", el.Name.Local)
	}
	for _, at := range el.Attr {
		local := strings.ToLower(at.Name.Local)
		if strings.HasPrefix(local, "on") {
			return fmt.Errorf("no event attribute %s", at.Name.Local)
		}
		if local == "href" && !localLink(at.Value) {
			return errors.New("an href must be a #fragment or a data:image/ URL")
		}
	}
	return nil
}

// localLink reports whether an href loads nothing from elsewhere: a
// fragment of the document, or an image embedded as a data URL.
func localLink(v string) bool {
	v = strings.TrimSpace(v)
	return strings.HasPrefix(v, "#") || strings.HasPrefix(strings.ToLower(v), "data:image/")
}

// imageMarkdown is the reference the web app shows as upload id, named
// name: its alt text loses the characters that would end it or the line
// and escapes those that would open inline Markdown, as the web app's
// own references do (web/src/lib/descriptionimages.ts imageRef).
func imageMarkdown(name string, id int64) string {
	var alt strings.Builder
	for _, r := range name {
		switch r {
		case '[', ']', '\n', '\r':
			alt.WriteRune(' ')
		case '\\', '*', '_', '`', '~':
			alt.WriteRune('\\')
			alt.WriteRune(r)
		default:
			alt.WriteRune(r)
		}
	}
	return fmt.Sprintf("![%s](%s%d)", alt.String(), uploadRoute, id)
}
