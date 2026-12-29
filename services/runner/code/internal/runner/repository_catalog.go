package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/repositorycatalog"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
)

type githubCatalogSource struct{ b *Bench }

func (s githubCatalogSource) Describe() repositorycatalog.SourceState {
	v := s.b.GitHub.Status()
	detail := "Repositories visible to this personal token."
	if v.AuthMethod != "personal_token" {
		detail = "GitHub App access is limited to its installed repositories."
	}
	state := v.State
	if !s.b.Config.RepositoryCatalog.GitHub() {
		state = "disabled"
		detail = "GitHub discovery is disabled in Runner configuration."
	}
	return repositorycatalog.SourceState{ID: "github", Key: fmt.Sprintf("%d:%s:%s", v.UserID, v.AuthMethod, v.App.ClientID), State: state, Detail: detail}
}
func (s githubCatalogSource) Discover(ctx context.Context) ([]repositorycatalog.Entry, error) {
	rows := []repositorycatalog.Entry{}
	limit := s.b.Config.RepositoryCatalog.PageLimit()
	err := s.b.GitHub.WithAuthorization(ctx, func(token, method string) error {
		installations := []int64{0}
		if method != "personal_token" {
			installations = nil
			for page := 1; ; page++ {
				if page > limit {
					return errors.New("GitHub installation discovery is incomplete: page limit reached")
				}
				items, more, err := s.b.GitHubAPI.Installations(ctx, token, page)
				if err != nil {
					return err
				}
				for _, item := range items {
					installations = append(installations, item.ID)
				}
				if !more {
					break
				}
			}
		}
		for _, id := range installations {
			for page := 1; ; page++ {
				if page > limit {
					return errors.New("GitHub repository discovery is incomplete: page limit reached")
				}
				var items []github.Repository
				var more bool
				var err error
				if method == "personal_token" {
					items, more, err = s.b.GitHubAPI.UserRepositories(ctx, token, page)
				} else {
					items, more, err = s.b.GitHubAPI.Repositories(ctx, token, id, page)
				}
				if err != nil {
					return err
				}
				for _, item := range items {
					if !item.Disabled {
						rows = append(rows, repositorycatalog.Entry{Identity: "github:" + strings.ToLower(item.FullName), Name: item.FullName, GitHubID: item.ID, Description: item.Description, Topics: item.Topics})
					}
				}
				if !more {
					break
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, errors.New("GitHub discovery failed. Check connection access and retry; saved results are retained.")
	}
	return rows, nil
}
func (b *Bench) RepositoryCatalogSnapshot(ctx context.Context, refresh bool) ([]repositorycatalog.Entry, []repositorycatalog.SourceState, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	remote, state, err := b.RepositoryCatalog.Read(ctx, githubCatalogSource{b}, refresh)
	if err != nil {
		return nil, nil, err
	}
	local := []repositorycatalog.Entry{}
	registered := []repositorycatalog.Entry{}
	localState := repositorycatalog.SourceState{ID: "local", State: "ready", Detail: "Saved local discovery results."}
	for _, root := range b.RepositoryDiscovery.List().Roots {
		if root.ScannedAt > localState.UpdatedAt {
			localState.UpdatedAt = root.ScannedAt
		}
		if root.Truncated || root.Skipped > 0 {
			localState.State = "partial"
			localState.Detail = "Some folders were skipped or the scan limit was reached. Choose a narrower folder to find more repositories."
		}
		for _, r := range root.Candidates {
			name := r.Name
			if strings.HasPrefix(r.GitIdentity, "github:") {
				name = strings.TrimPrefix(r.GitIdentity, "github:")
			}
			local = append(local, repositorycatalog.Entry{Identity: r.GitIdentity, Name: name, LocalPath: r.Path})
		}
	}
	if b.Collections != nil {
		for _, r := range b.Collections.Repositories() {
			identity := b.Collections.RepositoryIdentity(r.ID)
			name := r.Name
			if name == "" {
				name = r.ID
			}
			if strings.HasPrefix(identity, "github:") {
				name = strings.TrimPrefix(identity, "github:")
			}
			registered = append(registered, repositorycatalog.Entry{Identity: identity, Name: name, RepositoryID: r.ID, LocalPath: r.Path, GitHubID: r.GitHubID})
		}
	}
	return repositorycatalog.Merge(registered, local, remote), []repositorycatalog.SourceState{state, localState}, nil
}

// PrepareWorkspace owns source materialization; clients submit stable identities,
// never temporary UI paths. Successful sources are reused when the request retries.
func (b *Bench) PrepareWorkspace(ctx context.Context, key, workspaceID, name, branch string, identities []string, progress func(string, string) error) (collections.Collection, error) {
	return b.prepareWorkspace(ctx, key, workspaceID, name, branch, identities, nil, nil, nil, progress)
}

// PrepareWorkspaceFrom is PrepareWorkspace with the branch each repository
// starts from, by identity (start_from.go): a repository not named starts
// from its remembered branch, else origin's default; one named is
// remembered for the next workspace.
func (b *Bench) PrepareWorkspaceFrom(ctx context.Context, key, workspaceID, name, branch string, identities []string, starts map[string]string, progress func(string, string) error) (collections.Collection, error) {
	return b.prepareWorkspace(ctx, key, workspaceID, name, branch, identities, starts, nil, nil, progress)
}

// AddRequestedRepositories is PrepareWorkspace adding to a workspace in
// answer to an agent's request (repository_requests.go): once the
// repositories are added, the request is answered with them and the agent told.
func (b *Bench) AddRequestedRepositories(ctx context.Context, key, workspaceID, requestID string, identities []string, starts map[string]string, progress func(string, string) error) (collections.Collection, error) {
	request, err := b.checkRepositoryRequest(requestID, workspaceID)
	if err != nil {
		return collections.Collection{}, err
	}
	return b.prepareWorkspace(ctx, key, workspaceID, "", "", identities, starts, request, nil, progress)
}

// CatalogRepository is the Runner repository for a catalog identity, added
// from its local checkout or cloned from GitHub first, as PrepareWorkspace
// does for each repository it is given.
func (b *Bench) CatalogRepository(ctx context.Context, identity string) (string, error) {
	if b.Collections == nil {
		return "", errors.New("workspace storage unavailable")
	}
	rows, _, err := b.RepositoryCatalogSnapshot(ctx, false)
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if row.Identity == identity {
			return b.materializeRepository(ctx, identity, row, func(string, string) error { return nil })
		}
	}
	return "", fmt.Errorf("repository %s is no longer in the catalog; refresh and retry", identity)
}

// materializeRepository makes a catalog row a Runner repository: a local
// checkout is added, a GitHub repository cloned; one already on the Runner
// is checked against what GitHub now has under its name.
func (b *Bench) materializeRepository(ctx context.Context, id string, row repositorycatalog.Entry, progress func(string, string) error) (string, error) {
	repoID := row.RepositoryID
	if repoID != "" {
		if err := b.replacedCopy(ctx, id, row.Name, repoID); err != nil {
			return "", fmt.Errorf("could not prepare %s: %w", row.Name, err)
		}
		return repoID, nil
	}
	var repo collections.Repository
	var err error
	if row.LocalPath != "" {
		repo, err = b.Collections.AddLocalRepository(ctx, row.LocalPath, "")
	} else if row.GitHubID > 0 {
		err = b.GitHub.WithCredential(ctx, func(token string) error {
			remote, e := b.GitHubAPI.Repository(ctx, token, row.GitHubID)
			if e != nil {
				return e
			}
			if "github:"+strings.ToLower(remote.FullName) != id {
				// The ID Lazybox listed under this name is another
				// name's now: the name means another repository.
				return &RepositoryReplaced{Identity: id, Name: row.Name}
			}
			repo, e = b.RepositoryImporter.ImportWithProgress(ctx, remote, token, func(message string) error { return progress(id, row.Name+" · "+message) })
			return e
		})
	} else {
		err = errors.New("repository has no usable source")
	}
	if err != nil {
		return "", fmt.Errorf("could not prepare %s: %w", row.Name, err)
	}
	return repo.ID, nil
}

func (b *Bench) prepareWorkspace(ctx context.Context, key, workspaceID, name, branch string, identities []string, starts map[string]string, request *RepositoryRequest, origin *collections.Origin, progress func(string, string) error) (collections.Collection, error) {
	if b.Collections == nil {
		return collections.Collection{}, errors.New("workspace storage unavailable")
	}
	if strings.TrimSpace(key) == "" {
		return collections.Collection{}, errors.New("request key is required")
	}
	if len(identities) > 64 {
		return collections.Collection{}, errors.New("select at most 64 repositories")
	}
	if err := checkStarts(starts); err != nil {
		return collections.Collection{}, err
	}
	if workspaceID == "" && (strings.TrimSpace(name) == "" || len(name) > 128 || strings.IndexFunc(name, unicode.IsControl) >= 0) {
		return collections.Collection{}, errors.New("workspace name must contain 1–128 bytes")
	}
	if workspaceID != "" {
		if _, err := b.Collections.Get(workspaceID); err != nil {
			return collections.Collection{}, err
		}
	}
	rows, _, err := b.RepositoryCatalogSnapshot(ctx, false)
	if err != nil {
		return collections.Collection{}, err
	}
	byID := map[string]repositorycatalog.Entry{}
	for _, row := range rows {
		byID[row.Identity] = row
	}
	var requestID string
	var public RepositoryCandidate
	if request != nil {
		requestID = request.ID
		if candidate, ok := request.Match(); ok && candidate.PublicID > 0 {
			public = candidate
		} else if !ok && request.State == RequestPending {
			// Older cards and transient lookup failures have no candidate. Only
			// allow the exact requested identity on an explicit Add.
			if name := publicRepositoryName(request.Query); name != "" {
				id := "github:" + name
				if _, listed := byID[id]; !listed {
					public = RepositoryCandidate{Identity: id, Name: name}
				}
			}
		}
		if public.Identity != "" {
			byID[public.Identity] = repositorycatalog.Entry{Identity: public.Identity, Name: public.Name, GitHubID: public.PublicID}
		}
	}
	seen := map[string]bool{}
	for _, id := range identities {
		if _, ok := byID[id]; !ok {
			return collections.Collection{}, fmt.Errorf("repository %s is no longer in the catalog; refresh and retry", id)
		}
		if seen[id] {
			return collections.Collection{}, errors.New("duplicate repository selection")
		}
		seen[id] = true
	}
	members := []collections.MemberSpec{}
	var plans []startPlan
	for _, id := range identities {
		row := byID[id]
		if err = progress(id, "Preparing "+row.Name); err != nil {
			return collections.Collection{}, err
		}
		var repoID string
		if public.Identity != "" && public.Identity == id {
			repoID, err = b.importPublicRepository(ctx, public, progress)
		} else {
			repoID, err = b.materializeRepository(ctx, id, row, progress)
		}
		if err != nil {
			return collections.Collection{}, err
		}
		// Recent branches are suggestions. Only this request can override the default.
		start, chosen := starts[id]
		base, plan, err := b.resolveStart(ctx, id, repoID, row.Name, strings.TrimSpace(start), chosen, progress)
		if err != nil {
			return collections.Collection{}, err
		}
		plans = append(plans, plan)
		members = append(members, collections.MemberSpec{RepositoryID: repoID, BaseRef: base})
	}
	if err = progress("", "Creating worktrees"); err != nil {
		return collections.Collection{}, err
	}
	var workspace collections.Collection
	before := map[string]bool{}
	if workspaceID != "" {
		ensure := requestID != ""
		if existing, err := b.Collections.Get(workspaceID); err == nil {
			for _, m := range existing.Members {
				before[m.Name] = m.Ready
				if !m.Ready && seen[b.Collections.RepositoryIdentity(m.RepositoryID)] {
					ensure = true // setup will finish this selected worktree during recovery
				}
			}
		}
		if ensure {
			workspace, err = b.Collections.EnsureRepositories(ctx, workspaceID, key, members)
		} else {
			workspace, err = b.Collections.AddRepositories(ctx, workspaceID, key, members)
		}
	} else {
		// A branch the person chose (by default named after the workspace) names
		// every repository's worktree; the Runner's own default otherwise.
		if branch = strings.TrimSpace(branch); branch != "" {
			for i := range members {
				members[i].Branch = branch
			}
		}
		workspace, err = b.Collections.Create(ctx, key, collections.Spec{Name: strings.TrimSpace(name), Members: members, Origin: origin})
	}
	if err != nil {
		return workspace, err
	}
	// The next workspace of each repository starts where this one did.
	b.rememberStarts(plans)
	// The new worktrees exist: copy listed files and start setup (or say
	// which scripts wait for approval). Setup runs on in the Actions panel.
	added := []string{}
	for _, m := range workspace.Members {
		if m.Ready && !before[m.Name] {
			added = append(added, m.Name)
		}
	}
	if len(added) > 0 {
		_ = b.WorkspaceCreated(ctx, workspace.ID, added, func(message string) error { return progress("", message) })
	}
	if workspaceID != "" {
		// An agent waiting for one of these repositories is told it is here.
		if err := b.repositoriesAdded(workspace, requestID, identities); err != nil {
			return workspace, err
		}
	}
	return workspace, nil
}
