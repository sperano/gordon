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

// match is the Vikunja attachment id the match at loc (re's submatch
// indices in body) links, or false for another host's URL: an absolute
// one of a host not Vikunja's, or a host-relative path inside a longer
// URL (//host/..., ftp://host/..., https://host/prefix/...).
func (r *Rewriter) match(body string, loc []int) (int64, bool) {
	if loc[2] >= 0 {
		if !slices.Contains(r.hosts, strings.ToLower(body[loc[2]:loc[3]])) {
			return 0, false
		}
	} else if loc[0] > 0 && !strings.ContainsRune(relativeBefore, rune(body[loc[0]-1])) {
		return 0, false
	}
	id, err := strconv.ParseInt(body[loc[4]:loc[5]], 10, 64)
	return id, err == nil
}

// relativeBefore are the characters a host-relative attachment URL may
// follow: the start of an attribute value, of a Markdown link target, or
// of a word.
const relativeBefore = "\"'(=> \t\r\n"

// Refs are the Vikunja attachment ids body links, each once, in order.
func (r *Rewriter) Refs(body string) []int64 {
	var out []int64
	for _, loc := range r.re.FindAllStringSubmatchIndex(body, -1) {
		if id, ok := r.match(body, loc); ok && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// Apply rewrites each URL of an attachment stored (its Vikunja id in
// stored, mapped to its Gordon id) to AttachmentRoute; the others stay.
func (r *Rewriter) Apply(body string, stored map[int64]int64) string {
	var b strings.Builder
	last := 0
	for _, loc := range r.re.FindAllStringSubmatchIndex(body, -1) {
		id, ok := r.match(body, loc)
		if gordon, found := stored[id]; ok && found {
			b.WriteString(body[last:loc[0]])
			b.WriteString(AttachmentRoute + strconv.FormatInt(gordon, 10))
			last = loc[1]
		}
	}
	b.WriteString(body[last:])
	return b.String()
}
