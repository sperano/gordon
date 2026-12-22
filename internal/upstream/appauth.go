package upstream

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/githubapp"
)

// AppTokens mints the GitHub App's installation tokens
// (*githubapp.App): repo is the repository's name, without its owner.
type AppTokens interface {
	Token(ctx context.Context, repo string, perms map[string]string) (string, error)
}

// GitHubAppAuth authorizes GitHub reads with App installation tokens
// narrowed to the read's repository and githubapp.Read, so the reads
// count against the App's rate limit and a leaked read token cannot
// write. The App caches each repository's token and renews it before it
// expires.
type GitHubAppAuth struct{ App AppTokens }

// reposPrefix starts every path the GitHub reader reads.
const reposPrefix = "/repos/"

// Authorization mints (or reuses) the token of path's repository. A path
// outside /repos/<owner>/<name> is Invalid; a refused mint is
// Unauthorized, a rate-limited one RateLimited, anything else Unavailable.
func (a GitHubAppAuth) Authorization(ctx context.Context, path string) (string, error) {
	name, ok := repoName(path)
	if !ok {
		return "", &Error{Provider: ProviderGitHub, Class: Invalid,
			Err: fmt.Errorf("no repository in %q to mint a read token for", path)}
	}
	return mintAuthorization(ctx, a.App, name, githubapp.Read)
}

// mintAuthorization is the Authorization header value of a token app
// mints for repo with perms: a refused mint is Unauthorized, a
// rate-limited one RateLimited, anything else Unavailable.
func mintAuthorization(ctx context.Context, app AppTokens, repo string, perms map[string]string) (string, error) {
	t, err := app.Token(ctx, repo, perms)
	switch {
	case errors.Is(err, githubapp.ErrRefused):
		return "", &Error{Provider: ProviderGitHub, Class: Unauthorized, Err: err}
	case errors.Is(err, githubapp.ErrRateLimited):
		return "", &Error{Provider: ProviderGitHub, Class: RateLimited, Err: err}
	case err != nil:
		return "", err
	}
	return "Bearer " + t, nil
}

// repoName is the repository name of a /repos/<owner>/<name>[/...] path,
// when owner/name is a SafeRepository.
func repoName(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, reposPrefix)
	if !ok {
		return "", false
	}
	parts := strings.SplitN(rest, "/", 3)
	if len(parts) < 2 || !SafeRepository(parts[0]+"/"+parts[1]) {
		return "", false
	}
	return parts[1], true
}
