package runner

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitidentity"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/repositories"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

// Account and installation listings omit unrelated public repositories. Only
// send an explicit GitHub identity to GitHub, never a fuzzy name or local path.
func publicRepositoryName(query string) string {
	name := gitidentity.GitHubName(query)
	if name == "" {
		q := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(query), "github:"), "github.com/")
		if strings.Count(q, "/") != 1 {
			return ""
		}
		name = gitidentity.GitHubName("https://github.com/" + q)
	}
	return name
}

func (b *Bench) publicRepository(ctx context.Context, query string) (github.Repository, error) {
	missing := errors.New("could not verify this public GitHub repository. Check the name and connection, then retry")
	if !b.Config.RepositoryCatalog.GitHub() || b.GitHubAPI == nil {
		return github.Repository{}, errors.New("GitHub discovery is disabled")
	}
	name := publicRepositoryName(query)
	if name == "" {
		return github.Repository{}, missing
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	repo, err := b.GitHubAPI.RepositoryNamed(ctx, "", name)
	if err != nil || repo.Private || !strings.EqualFold(repo.FullName, name) || repositories.Validate(repo) != nil {
		return github.Repository{}, missing
	}
	return repo, nil
}

func (b *Bench) importPublicRepository(ctx context.Context, c RepositoryCandidate, progress func(string, string) error) (string, error) {
	remote, err := b.publicRepository(ctx, c.Name)
	if err != nil {
		return "", err
	}
	if c.PublicID != 0 && remote.ID != c.PublicID {
		return "", &RepositoryReplaced{Identity: c.Identity, Name: c.Name}
	}
	repo, err := b.RepositoryImporter.ImportWithProgress(ctx, remote, "", func(message string) error { return progress(c.Identity, c.Name+" · "+message) })
	if err != nil {
		return "", err
	}
	if repo.GitHubID != remote.ID || b.Collections.RepositoryIdentity(repo.ID) != c.Identity {
		return "", &RepositoryReplaced{Identity: c.Identity, Name: c.Name, HasCopy: true}
	}
	return repo.ID, nil
}
