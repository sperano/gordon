package upstream

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"

	"github.com/sperano/gordon/internal/event"
)

// The image build intake's GitHub reads (fonderie's internal/github
// heads, compare and checks), through the same read-only App tokens.

// Compare statuses where head is not ahead of base: the comparison then
// misses what base has that head lacks.
const (
	compareBehind   = "behind"
	compareDiverged = "diverged"
)

// checkRunPageSize is the one page of check runs read per commit, as
// Hollingsworth's image_build_dispatch.CHECK_RUN_PAGE_SIZE.
const checkRunPageSize = 100

// ErrIncompleteCompare is a comparison listing GitHub's maximum of files:
// it may have left some out.
var ErrIncompleteCompare = errors.New("the comparison lists GitHub's maximum of files")

// BranchHead reads the commit at the head of branch: GET
// /repos/{repo}/branches/{branch}, field commit.sha.
func (g GitHub) BranchHead(ctx context.Context, repo, branch string) (string, error) {
	if !SafeRepository(repo) || branch == "" {
		return "", &Error{Provider: ProviderGitHub, Class: Invalid, Err: fmt.Errorf("branch %q of %q", branch, repo)}
	}
	var b struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	path := fmt.Sprintf("/repos/%s/branches/%s", repo, url.PathEscape(branch))
	err := g.Client.get(ctx, path, nil, &b, func() error {
		if !event.IsCommitSHA(b.Commit.SHA) {
			return fmt.Errorf("branch %s of %s: commit.sha %q is not a commit", branch, repo, b.Commit.SHA)
		}
		return nil
	})
	return b.Commit.SHA, err
}

// comparison is the part of a compare answer NetChanges reads.
type comparison struct {
	Status string `json:"status"`
	Files  []struct {
		Filename         string `json:"filename"`
		PreviousFilename string `json:"previous_filename"`
	} `json:"files"`
}

func (c comparison) names() []string {
	var out []string
	for _, f := range c.Files {
		out = append(out, f.Filename)
		if f.PreviousFilename != "" {
			out = append(out, f.PreviousFilename)
		}
	}
	return out
}

// NetChanges returns, sorted and once each, the files whose content
// differs between base and head, a renamed file under both names: GET
// /repos/{repo}/compare/{base}...{head}, which diffs head against the
// merge base. When head is ahead of base (or the same commit) that is
// base itself; when head is behind or diverged (a force push), the
// reverse comparison is read too: a file that differs between base and
// head differs from their merge base in one of them. A comparison at
// GitHub's file limit fails with ErrIncompleteCompare.
func (g GitHub) NetChanges(ctx context.Context, repo, base, head string) ([]string, error) {
	if !SafeRepository(repo) || !event.IsCommitSHA(base) || !event.IsCommitSHA(head) {
		return nil, &Error{Provider: ProviderGitHub, Class: Invalid,
			Err: fmt.Errorf("compare %q of %q with %q", head, repo, base)}
	}
	forward, err := g.compare(ctx, repo, base, head)
	if err != nil {
		return nil, err
	}
	files := forward.names()
	switch forward.Status {
	case compareAhead, compareIdentical:
	case compareBehind, compareDiverged:
		reverse, err := g.compare(ctx, repo, head, base)
		if err != nil {
			return nil, err
		}
		files = append(files, reverse.names()...)
	default:
		return nil, fmt.Errorf("comparing %s...%s of %s: unknown status %q", base, head, repo, forward.Status)
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

func (g GitHub) compare(ctx context.Context, repo, base, head string) (comparison, error) {
	var out comparison
	path := fmt.Sprintf("/repos/%s/compare/%s...%s", repo, base, head)
	if err := g.Client.get(ctx, path, url.Values{"per_page": {"1"}}, &out, nil); err != nil {
		return comparison{}, err
	}
	if len(out.Files) >= compareFilesCap {
		return comparison{}, fmt.Errorf("comparing %s...%s of %s: %w", base, head, repo, ErrIncompleteCompare)
	}
	return out, nil
}

// CheckRun is the latest check run of one name on a commit.
type CheckRun struct {
	Name, Status, Conclusion string
}

// LatestCheckRuns reads the latest check run of each name on sha: GET
// /repos/{repo}/commits/{sha}/check-runs?per_page=100, one page. The
// latest is the highest id (a re-run is a new run with a higher id), as
// Hollingsworth's image_build_dispatch.latest_check_runs keeps it; the
// runs come in the order of their name's first appearance, a run without
// a name left out.
func (g GitHub) LatestCheckRuns(ctx context.Context, repo, sha string) ([]CheckRun, error) {
	if !SafeRepository(repo) || !event.IsCommitSHA(sha) {
		return nil, &Error{Provider: ProviderGitHub, Class: Invalid, Err: fmt.Errorf("check runs of %q on %q", sha, repo)}
	}
	var out struct {
		CheckRuns []struct {
			ID         int64  `json:"id"`
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"check_runs"`
	}
	path := fmt.Sprintf("/repos/%s/commits/%s/check-runs", repo, sha)
	if err := g.Client.get(ctx, path, url.Values{"per_page": {strconv.Itoa(checkRunPageSize)}}, &out, nil); err != nil {
		return nil, err
	}
	index := map[string]int{}
	var ids []int64
	var latest []CheckRun
	for _, r := range out.CheckRuns {
		if r.Name == "" {
			continue
		}
		i, ok := index[r.Name]
		switch {
		case !ok:
			index[r.Name] = len(latest)
			latest = append(latest, CheckRun{r.Name, r.Status, r.Conclusion})
			ids = append(ids, r.ID)
		case r.ID > ids[i]:
			latest[i], ids[i] = CheckRun{r.Name, r.Status, r.Conclusion}, r.ID
		}
	}
	return latest, nil
}
