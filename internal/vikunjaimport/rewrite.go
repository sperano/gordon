package vikunjaimport

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// AttachmentRoute is where the web app serves an imported attachment's
// content: a Vikunja attachment URL in an imported body is rewritten to
// it (same origin, so the page's Content Security Policy admits it).
const AttachmentRoute = "/api/attachments/"

// Rewriter finds the Vikunja attachment URLs in Vikunja HTML (an image
// the editor embedded, a link to a file) and rewrites each to its
// imported copy.
type Rewriter struct {
	re    *regexp.Regexp
	hosts []string
}

// NewRewriter matches the attachment URLs of the Vikunja API at apiURL
// (GORDON_VIKUNJA_URL, e.g. https://vikunja.example/api/v1): absolute on
// its host or on the hosts of webURLs (the Vikunja web app's), or
// relative to the host. Another host's URL of the same shape is left.
func NewRewriter(apiURL string, webURLs ...string) (*Rewriter, error) {
	api, err := url.Parse(apiURL)
	if err != nil {
		return nil, err
	}
	rw := &Rewriter{hosts: []string{strings.ToLower(api.Host)}}
	for _, w := range webURLs {
		u, err := url.Parse(w)
		if err != nil {
			return nil, err
		}
		if h := strings.ToLower(u.Host); h != "" && !slices.Contains(rw.hosts, h) {
			rw.hosts = append(rw.hosts, h)
		}
	}
	path := regexp.QuoteMeta(strings.TrimRight(api.Path, "/"))
	rw.re, err = regexp.Compile(`(?i)(?:https?://([^/"'\s<>]+))?` + path + `/tasks/\d+/attachments/(\d+)`)
	return rw, err
}

// match is the Vikunja attachment id m (a match of re) links, or false
// for another host's URL.
func (r *Rewriter) match(m []string) (int64, bool) {
	if m[1] != "" && !slices.Contains(r.hosts, strings.ToLower(m[1])) {
		return 0, false
	}
	id, err := strconv.ParseInt(m[2], 10, 64)
	return id, err == nil
}

// Refs are the Vikunja attachment ids body links, each once, in order.
func (r *Rewriter) Refs(body string) []int64 {
	var out []int64
	for _, m := range r.re.FindAllStringSubmatch(body, -1) {
		if id, ok := r.match(m); ok && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// Apply rewrites each URL of an attachment stored (its Vikunja id in
// stored, mapped to its Gordon id) to AttachmentRoute; the others stay.
func (r *Rewriter) Apply(body string, stored map[int64]int64) string {
	return r.re.ReplaceAllStringFunc(body, func(s string) string {
		id, ok := r.match(r.re.FindStringSubmatch(s))
		if gordon, found := stored[id]; ok && found {
			return AttachmentRoute + strconv.FormatInt(gordon, 10)
		}
		return s
	})
}
