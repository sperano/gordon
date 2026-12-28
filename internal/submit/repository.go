package submit

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sperano/gordon/internal/githubapp"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/outcome"
	"github.com/sperano/gordon/internal/store"
)

// RepositoryHeldDetail is the detail of the notice of a run held back
// because its repository is missing or the App's installation cannot
// see it; RepositoryHeldKeyPrefix starts its transcript key, followed
// by the run's Task name, so each run says it once.
const (
	RepositoryHeldDetail    = "repository-held"
	RepositoryHeldKeyPrefix = "repository-held/"
)

// Repositories tells whether the GitHub App's installation can see a
// repository (owner/name): a repository a project is declared with
// before it is created or added to the App (an onboarding) cannot be
// cloned, so its runs are held back until it can.
type Repositories interface {
	Visible(ctx context.Context, repository string) (bool, error)
}

// Notices records the hold notice on a held run's task.
type Notices interface {
	RecordKeyedEntry(ctx context.Context, e store.TranscriptEntry) error
}

// AppRepositories is Repositories through the App's installation
// tokens (*githubapp.App): a read token minted for the repository is
// refused as githubapp.ErrRepoNotInstalled while the installation cannot
// see it. The App caches the token and holds a refusal for a while, so
// a held run retrying does not mint each time.
type AppRepositories struct {
	App interface {
		Token(ctx context.Context, repo string, perms map[string]string) (string, error)
	}
}

// Visible reports whether the installation can see repository.
func (a AppRepositories) Visible(ctx context.Context, repository string) (bool, error) {
	_, name, ok := strings.Cut(repository, "/")
	if !ok || name == "" {
		return false, fmt.Errorf("repository %q: want owner/name", repository)
	}
	_, err := a.App.Token(ctx, name, githubapp.Read)
	switch {
	case errors.Is(err, githubapp.ErrRepoNotInstalled):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

// repository is the repository the run's Task clones: the one of the
// project whose Workspace it runs in, "" when no project has it.
func (e *Executor) repository(r store.SubmitRun) string {
	ws := r.Task.WorkspaceName()
	if ws == "" {
		return ""
	}
	for _, p := range e.Projects {
		if p.Workspace == ws {
			return p.Repository
		}
	}
	return ""
}

// repositoryHold defers a run whose repository the App's installation
// cannot see, telling its task once, rather than creating a Task whose
// clone can only fail. A check that fails (an outage, a spent rate
// limit) does not hold the run: it is logged, and the run is submitted.
func (e *Executor) repositoryHold(ctx context.Context, r store.SubmitRun) error {
	repo := e.repository(r)
	if e.Repositories == nil || repo == "" {
		return nil
	}
	visible, err := e.Repositories.Visible(ctx, repo)
	if err != nil {
		e.Log.Warn("repository visibility not read; submitting", "task", r.Name, "repository", repo, "error", err)
		return nil
	}
	if visible {
		return nil
	}
	e.count(ResultRepository)
	held := fmt.Errorf("repository %s is not created or not installed for the GitHub App yet", repo)
	if err := e.noteRepositoryHold(ctx, r, repo); err != nil {
		// The deferral retries it: the notice's key records it once.
		e.Log.Warn("repository hold notice not recorded", "task", r.Name, "error", err)
	}
	return outcome.Deferred(held, LimitRepository, e.BusyDelay)
}

// noteRepositoryHold records, on the held run's task (none for a run of
// none), the notice naming its missing repository, once per run.
func (e *Executor) noteRepositoryHold(ctx context.Context, r store.SubmitRun, repo string) error {
	if r.TaskID <= 0 || e.Notices == nil {
		return nil
	}
	err := e.Notices.RecordKeyedEntry(ctx, store.TranscriptEntry{TaskID: r.TaskID, Source: store.SourceGordon,
		Kind: store.KindNotice, Author: e.Author, Detail: RepositoryHeldDetail, Ref: repo,
		Key: RepositoryHeldKeyPrefix + r.Name, Body: repositoryHeldText(r.Name, repo)})
	if err != nil {
		return fmt.Errorf("recording repository hold notice: %w", err)
	}
	return nil
}

// repositoryHeldText is the notice of run held back for repo.
func repositoryHeldText(run, repo string) string {
	return notice.PlainText(fmt.Sprintf("Run %s is held: repository %s is not created or not installed for "+
		"the GitHub App yet, so its clone would fail. It starts once the repository exists and the App can see it.",
		run, repo))
}
