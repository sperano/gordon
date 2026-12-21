package buildrequest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sperano/gordon/internal/buildcatalog"
)

const (
	// MaxRefLength bounds a manual request's ref, in characters.
	MaxRefLength = 200
	// MaxActorLength bounds a manual request's requestedBy, in
	// characters.
	MaxActorLength = 100
)

// BodyProblem is the one problem of a body that is not one JSON object
// of strings, alone.
const BodyProblem = "body: not a JSON object of strings id, image, environment, ref, requestedBy"

// manualBody is a signed image-build request's body; other fields are
// ignored.
type manualBody struct {
	ID          string `json:"id"`
	Image       string `json:"image"`
	Environment string `json:"environment"`
	Ref         string `json:"ref"`
	RequestedBy string `json:"requestedBy"`
}

// ParseManual decodes a signed image-build request's body into a manual
// request and lists every bad field of it, as fonderie's POST
// /api/v1/builds did: a body that is not one JSON object is the single
// problem BodyProblem; otherwise "id: ...", "image: ...",
// "environment: ...", "ref: ..." and "requestedBy: ...", in that order.
// The request is valid only without problems.
func ParseManual(body []byte, cat Catalog) (Request, []string) {
	var m manualBody
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&m); err != nil || !atEOF(dec) {
		return Request{}, []string{BodyProblem}
	}
	var problems []string
	if !ValidID(m.ID) {
		problems = append(problems, "id: "+IDRule)
	}
	problems = append(problems, catalogProblems(cat, m.Image, m.Environment)...)
	if msg := lineProblem(m.Ref, MaxRefLength); msg != "" {
		problems = append(problems, "ref: "+msg)
	}
	if msg := lineProblem(m.RequestedBy, MaxActorLength); msg != "" {
		problems = append(problems, "requestedBy: "+msg)
	}
	return Request{ID: m.ID, Image: m.Image, Environment: m.Environment, Kind: KindManual,
		Ref: m.Ref, RequestedBy: m.RequestedBy, Source: SourceAPI}, problems
}

// atEOF reports whether dec holds nothing but whitespace: More alone
// misses a stray '}' or ']'.
func atEOF(dec *json.Decoder) bool {
	var rest json.RawMessage
	return errors.Is(dec.Decode(&rest), io.EOF)
}

func catalogProblems(cat Catalog, image, environment string) []string {
	_, err := cat.Lookup(image, environment)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, buildcatalog.ErrUnknownImage):
		return []string{fmt.Sprintf("image: %q is not in the catalogue", image)}
	case errors.Is(err, buildcatalog.ErrWrongEnvironment):
		return []string{fmt.Sprintf("environment: image %q is not built for %q", image, environment)}
	}
	return []string{"image: " + err.Error()}
}

// lineProblem says why v is not a single line of 1 to limit characters;
// empty when it is.
func lineProblem(v string, limit int) string {
	switch {
	case v == "":
		return "required"
	case !utf8.ValidString(v):
		return "not UTF-8"
	case utf8.RuneCountInString(v) > limit:
		return fmt.Sprintf("over %d characters", limit)
	case strings.ContainsFunc(v, unicode.IsControl):
		return "must be a single line, without control characters"
	}
	return ""
}

// ManualBody is manual request r as the body of a signed image-build
// request (ParseManual's input): its id, image, environment, ref and
// requestedBy.
func (r Request) ManualBody() []byte {
	m := manualBody{ID: r.ID, Image: r.Image, Environment: r.Environment, Ref: r.Ref, RequestedBy: r.RequestedBy}
	body, _ := json.Marshal(m) //nolint:errchkjson // a struct of strings always encodes
	return body
}
