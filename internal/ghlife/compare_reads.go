package ghlife

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/worker"
)

// compareFileCap is the most files GitHub's compare lists: a comparison
// listing that many may have left some out.
const compareFileCap = 300

// compareRef is ref (a branch or a commit) escaped for a compare path,
// its slashes kept; an empty ref or one with ".." is refused for good.
func compareRef(ref string) (string, error) {
	if ref == "" || strings.Contains(ref, "..") {
		return "", outcome.Permanent(fmt.Errorf("ref %q", ref))
	}
	parts := strings.Split(ref, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/"), nil
}

// Compare is GitHub's comparison of head with base
// (/compare/{base}...{head}): head's status relative to base and the
// files changed since their merge base, each with its blob and patch.
func (r Reads) Compare(ctx context.Context, repo, base, head string) (worker.Comparison, error) {
	rp, err := repoOf(repo)
	if err != nil {
		return worker.Comparison{}, err
	}
	b, err := compareRef(base)
	if err != nil {
		return worker.Comparison{}, err
	}
	h, err := compareRef(head)
	if err != nil {
		return worker.Comparison{}, err
	}
	var answer struct {
		Status string               `json:"status"`
		Files  []worker.ChangedFile `json:"files"`
	}
	p := path("repos", rp.Owner, rp.Name, "compare") + "/" + b + "..." + h + "?per_page=1"
	if err := r.W.REST(ctx, rp, contentsRead, http.MethodGet, p, nil, &answer); err != nil {
		return worker.Comparison{}, err
	}
	return worker.Comparison{Status: answer.Status, Files: answer.Files,
		Truncated: len(answer.Files) >= compareFileCap}, nil
}
