package buildtask

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// Task names: fonderie's, which Hollingsworth's image_build_cli.py
// computes (image_build_task.py task_name) to follow a build by its Task.
const (
	namePrefix = "img-"
	// maxNameLength is a DNS label's.
	maxNameLength = 63
	// hashLength is how many hex digits of nameHash a Task name carries.
	hashLength = 8
)

// dnsLabel is an RFC 1123 label.
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// TaskName is img-<image>-<build id>-<hash>, lowercase, where hash is the
// first hashLength hex digits of the SHA-256 of the image, the build id
// and the attempt: image and id may both hold dashes, so the readable
// part alone can be the same for two builds, and a retried build's Task
// must differ from its earlier attempt's, which may still exist. The name
// is cut to 63 characters by shortening the image; the id and hash stay
// whole. A name that is still no DNS label is refused.
func TaskName(b store.ImageBuild) (string, error) {
	image, id := strings.ToLower(b.Image), strings.ToLower(b.ID)
	suffix := "-" + nameHash(b)
	room := maxNameLength - len(namePrefix) - len("-") - len(id) - len(suffix)
	if room < 1 {
		return "", fmt.Errorf("task name of build %q attempt %d would exceed %d characters", b.ID, b.Attempt, maxNameLength)
	}
	if len(image) > room {
		image = strings.TrimRight(image[:room], "-")
	}
	name := namePrefix + image + "-" + id + suffix
	if !dnsLabel.MatchString(name) {
		return "", fmt.Errorf("task name %q is not a DNS label", name)
	}
	return name, nil
}

// nameHash identifies a build's attempt in its Task name. The fields are
// NUL-separated, a byte none of them holds, so distinct triples hash
// distinct inputs; attempts below 1 count as 1, as the store does.
func nameHash(b store.ImageBuild) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%d", b.Image, b.ID, max(b.Attempt, 1)))
	return hex.EncodeToString(sum[:])[:hashLength]
}
