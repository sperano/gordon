// Package buildrequest is the image build intake's pure part, fonderie's
// internal/github matching and its manual request validation: which
// catalogued images a push builds, the request ids of branch-head
// requests, the body of a signed image-build request, and the
// queue-image-build action that carries a request from a routing
// decision to the scheduler (internal/buildqueue). It reads only the
// catalogue (internal/buildcatalog), so the router can decide on it.
package buildrequest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/buildcatalog"
)

// MaxIDLength bounds a build request id: the Kelos Task is named after
// it, so an id is lowercase, as Kubernetes object names are.
const MaxIDLength = 30

// idPattern is 1 to MaxIDLength of [a-z0-9-], starting and ending with a
// letter or digit, so the Task name ending in it is a DNS label.
var idPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,28}[a-z0-9])?$`)

// IDRule says what a valid build request id is.
var IDRule = fmt.Sprintf("must be 1 to %d of [a-z0-9-], starting and ending with a letter or digit", MaxIDLength)

// ValidID reports whether id is a valid build request id (IDRule).
func ValidID(id string) bool { return idPattern.MatchString(id) }

// The kinds of a request (store.BuildKind's values).
const (
	// KindManual builds the ref it was asked for.
	KindManual = "manual"
	// KindBranchHead builds the head of a branch; newer heads coalesce.
	KindBranchHead = "branch-head"
)

// The sources of a request (store.BuildSource's values).
const (
	SourceAPI       = "api"
	SourcePush      = "push"
	SourceReconcile = "reconcile"
)

// The prefixes of a branch-head request id (HeadID).
const (
	PushIDPrefix      = "push"
	ReconcileIDPrefix = "reconcile"
)

// headIDSHALength is how much of the SHA a branch-head request id keeps;
// headIDKeyLength how many hex digits of the key's hash follow it.
const (
	headIDSHALength = 12
	headIDKeyLength = 6
)

// HeadID is the id of the branch-head request prefix (push, reconcile)
// makes for sha on the key (image, environment): "<prefix>-<first 12 of
// sha>-<first 6 hex of SHA-256(image NUL environment)>", fonderie's
// queue.HeadRequestID. One push can build several images, and ids are
// global, so the key's hash keeps them apart; a redelivery of the same
// push gets the same id, which the scheduler answers with the row it
// already made.
func HeadID(prefix, image, environment, sha string) string {
	sum := sha256.Sum256([]byte(image + "\x00" + environment))
	return prefix + "-" + sha[:min(len(sha), headIDSHALength)] + "-" + hex.EncodeToString(sum[:])[:headIDKeyLength]
}

// HeadIDPrefixes are what the branch-head request ids of commit sha
// start with, whatever their key: one per id prefix (HeadID up to its
// key's hash).
func HeadIDPrefixes(sha string) []string {
	short := sha[:min(len(sha), headIDSHALength)]
	return []string{PushIDPrefix + "-" + short + "-", ReconcileIDPrefix + "-" + short + "-"}
}

// Request is one build request, as a queue-image-build action carries it
// (its Detail, as JSON) to the scheduler.
type Request struct {
	ID          string `json:"id"`
	Image       string `json:"image"`
	Environment string `json:"environment"`
	Kind        string `json:"kind"`
	// Ref is what a manual request builds; Branch and SHA the head a
	// branch-head request builds.
	Ref         string `json:"ref,omitempty"`
	Branch      string `json:"branch,omitempty"`
	SHA         string `json:"sha,omitempty"`
	RequestedBy string `json:"requested_by"`
	Source      string `json:"source"`
}

// Action is the queue-image-build action of r: its target is r's key,
// its value r's id, its detail r as JSON.
func (r Request) Action() action.Action {
	detail, _ := json.Marshal(r) //nolint:errchkjson // a struct of strings always encodes
	return action.QueueBuild(r.Image, r.Environment, r.ID, string(detail))
}

// FromAction decodes the request of a queue-image-build action, refusing
// one whose detail does not decode or disagrees with its target or value.
func FromAction(a action.Action) (Request, error) {
	var r Request
	if a.Kind != action.QueueImageBuild {
		return Request{}, fmt.Errorf("not a %s action: %s", action.QueueImageBuild, a.Kind)
	}
	if err := json.Unmarshal([]byte(a.Detail), &r); err != nil {
		return Request{}, fmt.Errorf("%s %s: detail: %w", a.Kind, a.Key, err)
	}
	if a.Target != action.BuildKey(r.Image, r.Environment) || a.Value != r.ID {
		return Request{}, fmt.Errorf("%s %s: detail names %s of %s/%s", a.Kind, a.Key, r.ID, r.Image, r.Environment)
	}
	return r, nil
}

// Catalog is the image catalogue the intake reads: *buildcatalog.Catalog.
type Catalog interface {
	Images() []buildcatalog.Image
	Lookup(image, environment string) (buildcatalog.Image, error)
}

// trimmedOr is s without surrounding space, or fallback when that is
// empty.
func trimmedOr(s, fallback string) string {
	if t := strings.TrimSpace(s); t != "" {
		return t
	}
	return fallback
}
