// Package argocd reads ArgoCD Applications from the Kubernetes API: the
// one question Gordon asks is whether an Application has synced a commit
// of a repository, which a post-merge step may wait for.
package argocd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
)

// API coordinates of an Application.
const (
	group    = "argoproj.io"
	version  = "v1alpha1"
	resource = "applications"
	// StatusSynced is an Application's sync status once its live state
	// matches its target revision.
	StatusSynced = "Synced"
	// maxBytes caps one Application read.
	maxBytes = 1 << 20
)

// Client reads Applications in one namespace.
type Client struct {
	BaseURL   string
	Namespace string
	// TokenFile is re-read for every request (projected tokens rotate);
	// "" sends no Authorization header (tests).
	TokenFile string
	HTTP      *http.Client
}

// Source is an Application source: its repository and the revision it
// tracks.
type Source struct {
	RepoURL string `json:"repoURL"`
}

// Application is the part of an Application Gordon reads.
type Application struct {
	Spec struct {
		Source  *Source  `json:"source"`
		Sources []Source `json:"sources"`
	} `json:"spec"`
	Status struct {
		Sync struct {
			Status    string   `json:"status"`
			Revision  string   `json:"revision"`
			Revisions []string `json:"revisions"`
		} `json:"sync"`
	} `json:"status"`
}

// ErrNotTracked is an Application with no source on the repository a
// step's merge commit belongs to: its revisions say nothing about it.
var ErrNotTracked = errors.New("the application does not track the repository")

// Revision is the revision the Application synced from repository
// (owner/name on GitHub), "" while it is not synced; ErrNotTracked when
// none of its sources is on that repository.
func (a Application) Revision(repository string) (string, error) {
	sources, revisions := a.Spec.Sources, a.Status.Sync.Revisions
	if a.Spec.Source != nil {
		sources, revisions = []Source{*a.Spec.Source}, []string{a.Status.Sync.Revision}
	}
	i := slices.IndexFunc(sources, func(s Source) bool { return sameRepository(s.RepoURL, repository) })
	if i < 0 {
		return "", ErrNotTracked
	}
	if a.Status.Sync.Status != StatusSynced || i >= len(revisions) {
		return "", nil
	}
	return revisions[i], nil
}

// sameRepository reports whether repoURL (https or ssh, with or without
// .git) is GitHub repository owner/name.
func sameRepository(repoURL, repository string) bool {
	u := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(repoURL), "/"), ".git")
	want := strings.ToLower(repository)
	for _, prefix := range []string{"https://github.com/", "git@github.com:", "ssh://git@github.com/"} {
		if rest, ok := strings.CutPrefix(u, prefix); ok {
			return rest == want
		}
	}
	return false
}

// Application reads the Application of that name.
func (c *Client) Application(ctx context.Context, name string) (Application, error) {
	u := fmt.Sprintf("%s/apis/%s/%s/namespaces/%s/%s/%s", c.BaseURL, group, version, url.PathEscape(c.Namespace),
		resource, url.PathEscape(name))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Application{}, err
	}
	req.Header.Set("Accept", "application/json")
	if c.TokenFile != "" {
		token, err := os.ReadFile(c.TokenFile)
		if err != nil {
			return Application{}, fmt.Errorf("argocd token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Application{}, fmt.Errorf("argocd application %s: %w", name, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	switch {
	case err != nil:
		return Application{}, fmt.Errorf("argocd application %s: %w", name, err)
	case len(body) > maxBytes:
		return Application{}, fmt.Errorf("argocd application %s: response over %d bytes", name, maxBytes)
	case resp.StatusCode != http.StatusOK:
		return Application{}, fmt.Errorf("argocd application %s: HTTP %d", name, resp.StatusCode)
	}
	var app Application
	if err := json.Unmarshal(body, &app); err != nil {
		return Application{}, fmt.Errorf("argocd application %s: %w", name, err)
	}
	return app, nil
}

// Commits answers whether one commit contains another on a repository
// (upstream.GitHub.Contains).
type Commits interface {
	Contains(ctx context.Context, repo, base, head string) (bool, error)
}

// Syncs answers whether an Application synced a commit.
type Syncs struct {
	Apps    *Client
	Commits Commits
}

// Synced reports whether Application app has synced commit sha of
// repository: it is Synced at a revision of that repository which
// contains sha.
func (s Syncs) Synced(ctx context.Context, app, repository, sha string) (bool, error) {
	a, err := s.Apps.Application(ctx, app)
	if err != nil {
		return false, err
	}
	rev, err := a.Revision(repository)
	if err != nil {
		return false, fmt.Errorf("argocd application %s: %w %s", app, err, repository)
	}
	if rev == "" {
		return false, nil
	}
	return s.Commits.Contains(ctx, repository, sha, rev)
}
