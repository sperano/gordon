package ghlife

import (
	"context"
	"errors"
	"log/slog"

	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/metrics"
	"github.com/sperano/gordon/internal/upstream"
)

// Gauge values of metrics.RepositoryNotInstalled.
const (
	repoInstalled    = 0
	repoNotInstalled = 1
)

// openPullRequests lists repo's open pull requests for a scan. A
// repository the App's installation cannot see (configured before it was
// created, as an onboarding does: githubapp.ErrRepoNotInstalled) is
// skipped, not an error: skipped is true, and the gauge is 1 for it
// until a list succeeds.
func openPullRequests(ctx context.Context, gh OpenPullRequests, m *metrics.Metrics, repo string) (prs []upstream.ListedPR, skipped bool, err error) {
	prs, err = gh.OpenPullRequests(ctx, repo)
	switch {
	case errors.Is(err, githubapp.ErrRepoNotInstalled):
		m.RepositoryNotInstalled.WithLabelValues(repo).Set(repoNotInstalled)
		return nil, true, nil
	case err == nil:
		m.RepositoryNotInstalled.WithLabelValues(repo).Set(repoInstalled)
	}
	return prs, false, err
}

// logNotInstalled logs, once per pass, the repositories a scan skipped
// because the App's installation cannot see them.
func logNotInstalled(log *slog.Logger, scan string, repos []string) {
	if len(repos) > 0 {
		log.Info(scan+" reconciliation skipped repositories the GitHub App cannot see", "repositories", repos)
	}
}
