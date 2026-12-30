// Package collections owns durable, Runner-local groups of Git worktrees.
// Collection lifetime is independent of an agent, a window, and session state.
package collections

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitidentity"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	petname "github.com/dustinkirkland/golang-petname"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/ownerlock"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
)

type Repository struct {
	Hidden    bool   `json:"hidden,omitempty"`
	ID        string `json:"id"`
	Path      string `json:"path"`
	Name      string `json:"name,omitempty"`
	SourceURL string `json:"sourceUrl,omitempty"`
	GitHubID  int64  `json:"githubId,omitempty"`
	// Home is the person's home checkout chosen in Settings (homes.go): a
	// regular checkout outside every workspace that Lazybox never changes or
	// deletes. Libraries written before it have none; a local repository's
	// source folder then serves as its home (Manager.Home).
	Home string `json:"home,omitempty"`
	// Unavailable says why the repository's folder could not be opened as a
	// Git repository when the Runner started (moved, deleted, unmounted).
	// The entry stays so its workspaces keep their record; nothing is created
	// from it until it is registered again (registerRepository). Never saved.
	Unavailable string `json:"-"`
}
type MemberSpec struct {
	Name         string `json:"name"`
	RepositoryID string `json:"repositoryId"`
	BaseRef      string `json:"baseRef,omitempty"`
	Branch       string `json:"branch,omitempty"`
}
type Spec struct {
	Name    string       `json:"name"`
	WorkID  string       `json:"workId,omitempty"`
	Members []MemberSpec `json:"members"`
	// The work item the workspace starts from (origin.go).
	Origin *Origin `json:"origin,omitempty"`
}
type Member struct {
	MemberSpec
	Path               string `json:"path"`
	BaseCommit         string `json:"baseCommit"`
	CommonDir          string `json:"commonDir"`
	Ready              bool   `json:"ready"`
	Standalone         bool   `json:"standalone,omitempty"`
	StandaloneIdentity string `json:"standaloneIdentity,omitempty"`
	ReuseTip           string `json:"reuseTip,omitempty"`
}

// ErrBranchExists indicates a branch is already present in a selected repository.
var ErrBranchExists = errors.New("branch already exists; choose a new collection branch")

type Collection struct {
	// ArchiveReceipt deduplicates feedback without exposing a workspace identifier.
	ArchiveReceipt          string            `json:"archiveReceipt,omitempty"`
	ConversationOrder       []string          `json:"conversationOrder,omitempty"`
	KeepArtifacts           bool              `json:"keepArtifacts,omitempty"`
	HourlyWorkflowReview    bool              `json:"hourlyWorkflowReview,omitempty"`
	Slug                    string            `json:"slug,omitempty"`
	LegacyRoot              bool              `json:"legacyRoot,omitempty"`
	Version                 int               `json:"version"`
	ID                      string            `json:"id"`
	Name                    string            `json:"name"`
	WorkID                  string            `json:"workId"`
	Root                    string            `json:"root"`
	State                   string            `json:"state"`
	Error                   string            `json:"error,omitempty"`
	Members                 []Member          `json:"members"`
	RequestKey              string            `json:"requestKey"`
	Fingerprint             string            `json:"fingerprint"`
	OwnerExecutionID        string            `json:"ownerExecutionId,omitempty"`
	OwnerExecutionIDs       []string          `json:"ownerExecutionIds,omitempty"`
	AddRequests             map[string]string `json:"addRequests,omitempty"`
	OwnershipUncertain      bool              `json:"-"`
	LastOwnershipResolution string            `json:"lastOwnershipResolution,omitempty"`
	// The work item it was started from, if any (origin.go).
	Origin *Origin `json:"origin,omitempty"`
	// When it was created, in Unix milliseconds; 0 for a workspace older than the field.
	CreatedAt int64 `json:"createdAt,omitempty"`
}

var component = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

// Manager serializes provisioning and attachment. The filesystem lock excludes
// other Runners even when they have different session-state directories.
type Manager struct {
	// mu serializes mutations, including Git work. recordsMu protects items
	// and order for readers that do not need to wait for those operations.
	// Writers hold mu and take recordsMu only to publish in-memory changes.
	mu sync.Mutex
	// reviving lets one repository revival (revive.go) run at a time.
	reviving sync.Mutex
	// making lets one MakeRepository (make_repository.go) run at a time.
	making            sync.Mutex
	recordsMu         sync.RWMutex
	root              string
	lock              *ownerlock.Lock
	repos             map[string]Repository
	common            map[string]string
	items             map[string]Collection
	finishingDeletion map[string]bool
	deletionWorkers   sync.WaitGroup
	ctx               context.Context
	cancel            context.CancelFunc
	closed            bool
	// adopted holds owners whose live agents this Runner re-attached: their
	// ownership is certain even though a previous Runner recorded it.
	adopted map[string]bool
	// files caches each workspace's file index for search and link resolution.
	files indexCache
	// order is the person's order of their workspaces (arrangement.go).
	order []string
	// starts is the branch each repository starts from, by identity (start_from.go).
	starts map[string]Start
	// sourcesRoot is the Runner's own folder for source copies; configured
	// names the repositories the Runner's configuration lists (adopt.go).
	sourcesRoot string
	configured  map[string]bool
	// health is each workspace's last member check (health.go), behind its
	// own lock: reading it never waits for Git work under mu.
	healthMu            sync.Mutex
	health              map[string]healthEntry
	instructionsLink    string
	instructionsEnabled bool
}

func New(root string, repositories []Repository) (*Manager, error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("collection worktreeRoot must be absolute")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	meta := filepath.Join(root, ".lazybox-collections")
	if err = os.MkdirAll(filepath.Join(meta, "records"), 0700); err != nil {
		return nil, err
	}
	lock, err := ownerlock.Acquire(filepath.Join(meta, "lock"))
	if errors.Is(err, ownerlock.ErrHeld) {
		return nil, errors.New("worktree root already owned by another Runner")
	}
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{root: root, lock: lock, repos: map[string]Repository{}, common: map[string]string{}, items: map[string]Collection{}, ctx: ctx, cancel: cancel, configured: map[string]bool{}, health: map[string]healthEntry{}}
	for _, r := range repositories {
		m.configured[r.ID] = true
	}
	fail := func(err error) (*Manager, error) { m.Close(); return nil, err }
	libraryData, loadErr := os.ReadFile(filepath.Join(meta, "repositories.json"))
	if loadErr != nil && !errors.Is(loadErr, os.ErrNotExist) {
		return fail(loadErr)
	}
	if loadErr == nil {
		var library []Repository
		if len(libraryData) > 1<<20 || json.Unmarshal(libraryData, &library) != nil || len(library) > 512 {
			return fail(errors.New("invalid repository library; preserve it for inspection"))
		}
		configured := map[string]Repository{}
		for _, r := range repositories {
			configured[r.ID] = r
		}
		for _, r := range library {
			if prior, ok := configured[r.ID]; ok {
				canonical, resolveErr := filepath.EvalSymlinks(prior.Path)
				// A folder that is gone is reported as unavailable below, not as a conflict.
				if resolveErr == nil && canonical != r.Path {
					return fail(errors.New("repository library conflicts with Runner configuration"))
				}
				for i := range repositories {
					if repositories[i].ID == r.ID {
						repositories[i].Hidden = r.Hidden
						repositories[i].Home = r.Home
						if resolveErr != nil {
							// Keep the canonical path the library recorded.
							repositories[i].Path = r.Path
						}
					}
				}
				continue
			}
			repositories = append(repositories, r)
		}
	}
	for _, r := range repositories {
		if !component.MatchString(r.ID) || m.repos[r.ID].ID != "" || !filepath.IsAbs(r.Path) {
			return fail(errors.New("invalid or duplicate repository id or non-absolute path"))
		}
		// One repository folder that is gone must not keep the Runner, and
		// every other workspace, from starting.
		common, err := m.openRepository(ctx, &r)
		if err != nil {
			r.Unavailable = err.Error()
			m.repos[r.ID] = r
			continue
		}
		m.repos[r.ID], m.common[r.ID] = m.resolveRepositorySource(ctx, r), common
	}
	entries, err := os.ReadDir(filepath.Join(meta, "records"))
	if err != nil {
		return fail(err)
	}
	if len(entries) > 16384 {
		return fail(errors.New("collection record capacity exceeded"))
	}
	keys, work := map[string]bool{}, map[string]bool{}
	for _, entry := range entries {
		// Atomic-write temporaries left by a crash never become records.
		if strings.HasPrefix(entry.Name(), ".record-") {
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".json") {
			return fail(errors.New("unexpected collection record"))
		}
		f, err := os.Open(filepath.Join(meta, "records", entry.Name()))
		if err != nil {
			return fail(err)
		}
		data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
		f.Close()
		if err != nil {
			return fail(err)
		}
		var c Collection
		if len(data) > 1<<20 || json.Unmarshal(data, &c) != nil || (c.Version != 1 && c.Version != 2 && c.Version != 3 && c.Version != 4) || !component.MatchString(c.ID) || c.ID+".json" != entry.Name() || !validRoot(root, c) || len(c.Members) > 64 || c.RequestKey == "" || keys[c.RequestKey] || c.WorkID == "" || work[c.WorkID] {
			return fail(errors.New("invalid collection record; preserve it for inspection"))
		}
		if c.State != "creating" && c.State != "ready" && c.State != "failed" && c.State != "archived" && c.State != "deleting" && c.State != "deleted" {
			return fail(errors.New("invalid collection state"))
		}
		names := map[string]bool{}
		for _, member := range c.Members {
			name := strings.ToLower(member.Name)
			if !component.MatchString(member.Name) || names[name] || member.Path != filepath.Join(c.Root, member.Name) || member.CommonDir == "" || member.BaseCommit == "" || member.Branch == "" {
				return fail(errors.New("invalid collection member record"))
			}
			names[name] = true
		}
		// The old Runner may have died without stopping its children. A missing
		// in-memory execution is not evidence that those writers have exited.
		if len(c.OwnerExecutionIDs) == 0 && c.OwnerExecutionID != "" {
			c.OwnerExecutionIDs = []string{c.OwnerExecutionID}
		}
		owners := map[string]bool{}
		for _, owner := range c.OwnerExecutionIDs {
			if !component.MatchString(owner) || owners[owner] {
				return fail(errors.New("invalid workspace session ownership"))
			}
			owners[owner] = true
		}
		if len(c.OwnerExecutionIDs) > 64 {
			return fail(errors.New("workspace session capacity exceeded"))
		}
		c.OwnershipUncertain = len(c.OwnerExecutionIDs) > 0
		if c.Version < 4 {
			c.Slug = filepath.Base(c.Root)
		}
		if c.Version == 1 {
			c.LegacyRoot = true
		}
		c.syncOwners()
		keys[c.RequestKey], work[c.WorkID], m.items[c.ID] = true, true, c
	}
	for _, c := range m.items {
		if _, err := m.refreshStandaloneLocked(context.Background(), c); err != nil {
			return fail(err)
		}
	}
	m.loadArrangement()
	m.loadStarts()
	return m, nil
}

// openRepository resolves r.Path to its canonical form and answers its Git
// common directory.
func (m *Manager) openRepository(ctx context.Context, r *Repository) (string, error) {
	path, err := filepath.EvalSymlinks(r.Path)
	if err != nil {
		return "", fmt.Errorf("repository %s: %w", r.ID, err)
	}
	r.Path = path
	common, err := m.git(ctx, r.Path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", fmt.Errorf("repository %s: %w", r.ID, err)
	}
	return filepath.EvalSymlinks(common)
}

// reopenLocked opens again a repository whose folder could not be opened when
// the Runner started. A source folder that comes back (restored, re-cloned,
// remounted) serves its workspaces at once, without a Runner restart. The
// caller holds m.mu.
func (m *Manager) reopenLocked(ctx context.Context, id string) {
	r, ok := m.repos[id]
	if !ok || (r.Unavailable == "" && m.common[id] != "") {
		return
	}
	common, err := m.openRepository(ctx, &r)
	if err != nil {
		r.Unavailable = err.Error()
		m.repos[id] = r
		return
	}
	r.Unavailable = ""
	m.repos[id], m.common[id] = m.resolveRepositorySource(ctx, r), common
}

func (m *Manager) Repositories() []Repository {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.repositories()
}

// Keep historical IDs available for existing workspaces, but expose one library
// entry per logical repository. Sorted IDs make selection stable across restart.
func (m *Manager) repositories() []Repository {
	out := make([]Repository, 0, len(m.repos))
	for _, r := range m.repos {
		if r.Hidden {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	unique := out[:0]
	seen := map[string]bool{}
	for _, r := range out {
		identity := m.identity(r.ID)
		if !seen[identity] {
			unique = append(unique, r)
			seen[identity] = true
		}
	}
	return unique
}

// Branch is the workspace's branch, the one a repository added to it gets
// (unless another worktree of that repository already holds it): the branch
// every member shares, as when the person named it at creation, else the one
// named after the workspace's folder.
func (c Collection) Branch() string {
	shared := ""
	for i, m := range c.Members {
		if i > 0 && m.Branch != shared {
			shared = ""
			break
		}
		shared = m.Branch
	}
	if shared != "" {
		return shared
	}
	return "feature/" + filepath.Base(c.Root)
}

func clone(c Collection) Collection {
	c.ConversationOrder = append([]string(nil), c.ConversationOrder...)
	c.Members = append([]Member(nil), c.Members...)
	c.OwnerExecutionIDs = append([]string(nil), c.OwnerExecutionIDs...)
	if c.Origin != nil {
		origin := *c.Origin
		c.Origin = &origin
	}
	requests := map[string]string{}
	for key, value := range c.AddRequests {
		requests[key] = value
	}
	c.AddRequests = requests
	return c
}
func (c *Collection) syncOwners() {
	if c.Slug == "" {
		c.Slug = filepath.Base(c.Root)
	}
	c.Version = 4
	c.OwnerExecutionID = ""
	if len(c.OwnerExecutionIDs) > 0 {
		c.OwnerExecutionID = c.OwnerExecutionIDs[0]
	}
}
func (m *Manager) List() []Collection {
	return m.list(false)
}

// ListForArtifacts includes tombstones whose saved documents remain accessible.
func (m *Manager) ListForArtifacts() []Collection {
	return m.list(true)
}

func (m *Manager) list(includeRetained bool) []Collection {
	m.recordsMu.RLock()
	defer m.recordsMu.RUnlock()
	out := make([]Collection, 0, len(m.items))
	for _, c := range m.items {
		if c.State != "deleted" || (includeRetained && c.KeepArtifacts) {
			out = append(out, clone(c))
		}
	}
	arrange(out, m.order)
	return out
}
func (m *Manager) Get(id string) (Collection, error) {
	m.recordsMu.RLock()
	defer m.recordsMu.RUnlock()
	c, ok := m.items[id]
	if !ok {
		return Collection{}, os.ErrNotExist
	}
	return clone(c), nil
}

// Create pins all base commits before provisioning. A failed or interrupted
// request retains its record and any completed worktrees; the same key retries
// that plan. It never force-checks out, resets, removes, or prunes work.
func (m *Manager) Create(ctx context.Context, key string, spec Spec) (Collection, error) {
	return m.create(ctx, key, spec, "")
}

// CreateReserved realizes the workspace ID already assigned to a Mission attempt.
func (m *Manager) CreateReserved(ctx context.Context, id string, spec Spec) (Collection, error) {
	if !component.MatchString(id) {
		return Collection{}, errors.New("invalid reserved workspace id")
	}
	return m.create(ctx, "reserved/"+id, spec, id)
}

const maxNameBytes = 128

// GeneratedName fits an automatically derived title into the workspace name
// limit, including any prefix the caller added. User-entered names still
// go through strict validation.
func GeneratedName(title string) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(title))
	if len(name) > maxNameBytes {
		end := maxNameBytes
		for !utf8.RuneStart(name[end]) {
			end--
		}
		name = name[:end]
	}
	return strings.TrimSpace(name)
}

func (m *Manager) create(ctx context.Context, key string, spec Spec, id string) (Collection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	spec.Members = append([]MemberSpec(nil), spec.Members...)
	if m.closed {
		return Collection{}, errors.New("collection manager closed")
	}
	if strings.TrimSpace(key) == "" || len(key) > 128 || strings.TrimSpace(spec.Name) == "" || len(spec.Name) > maxNameBytes || strings.IndexFunc(spec.Name, unicode.IsControl) >= 0 || len(spec.WorkID) > 512 || len(spec.Members) > 64 {
		return Collection{}, errors.New("request key, collection name and at most 64 worktrees required")
	}
	for i := range spec.Members {
		if spec.Members[i].BaseRef == "" {
			spec.Members[i].BaseRef = "HEAD"
		}
	}
	if err := spec.Origin.Validate(); err != nil {
		return Collection{}, err
	}
	// A retry is the same request when it names the same item; the snapshot
	// (its title, read again) may differ. Without an origin the fingerprint is
	// what it always was.
	identity := spec
	if spec.Origin != nil {
		identity.Origin = &Origin{Provider: spec.Origin.Provider, Key: spec.Origin.Key}
	}
	data, _ := json.Marshal(identity)
	hash := sha256.Sum256(data)
	fingerprint := hex.EncodeToString(hash[:])
	for _, c := range m.items {
		if c.RequestKey == key {
			if c.Fingerprint != fingerprint {
				return Collection{}, errors.New("request key already used for a different collection specification")
			}
			if c.State == "deleted" || c.State == "deleting" {
				return Collection{}, errors.New("workspace was deleted or cleanup is in progress")
			}
			if c.State == "ready" || c.State == "archived" {
				return clone(c), nil
			}
			return m.provision(ctx, clone(c))
		}
		if spec.WorkID != "" && c.WorkID == spec.WorkID {
			return Collection{}, errors.New("work record already has a collection")
		}
	}
	activeCount := 0
	for _, item := range m.items {
		if item.State != "deleted" && item.State != "archived" {
			activeCount++
		}
	}
	if activeCount >= 128 || len(m.items) >= 16384 {
		return Collection{}, errors.New("collection capacity exhausted")
	}
	if id == "" {
		id = commands.ID()
	} else if _, ok := m.items[id]; ok {
		return Collection{}, errors.New("reserved workspace already exists")
	}
	c := Collection{Version: 4, ID: id, Name: spec.Name, WorkID: spec.WorkID, State: "creating", RequestKey: key, Fingerprint: fingerprint, CreatedAt: time.Now().UnixMilli()}
	if spec.Origin != nil {
		origin := *spec.Origin
		if origin.StartedAt.IsZero() {
			origin.StartedAt = time.Now().UTC()
		}
		c.Origin = &origin
	}
	for attempt := 0; attempt < 32; attempt++ {
		slug := petname.Generate(3, "-")
		candidate := filepath.Join(m.root, slug)
		used := false
		for _, existing := range m.items {
			if strings.EqualFold(existing.Root, candidate) {
				used = true
				break
			}
		}
		if _, err := os.Lstat(candidate); !errors.Is(err, os.ErrNotExist) {
			used = true
		}
		if !used && component.MatchString(slug) {
			c.Slug = slug
			c.Root = candidate
			break
		}
	}
	if c.Root == "" {
		return Collection{}, errors.New("could not allocate a unique workspace folder")
	}

	if c.WorkID == "" {
		c.WorkID = c.ID
	}
	c, err := m.planMembers(ctx, c, spec.Members)
	if err != nil {
		return Collection{}, err
	}
	if err := m.save(c); err != nil {
		return Collection{}, err
	}
	return m.provision(ctx, c)
}

// AddRepositories extends the existing root; retries resume the same pinned plan.
// Existing worktrees and sessions are never recreated or moved.
func (m *Manager) AddRepositories(ctx context.Context, id, key string, specs []MemberSpec) (Collection, error) {
	return m.addRepositories(ctx, id, key, specs, false)
}

// EnsureRepositories satisfies an owner's repository request. An older
// unfinished addition may provision the selected repository during recovery.
func (m *Manager) EnsureRepositories(ctx context.Context, id, key string, specs []MemberSpec) (Collection, error) {
	return m.addRepositories(ctx, id, key, specs, true)
}

func (m *Manager) addRepositories(ctx context.Context, id, key string, specs []MemberSpec, ensure bool) (Collection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return Collection{}, os.ErrNotExist
	}
	c = clone(c)
	if m.closed || c.OwnershipUncertain || c.State == "archived" {
		return Collection{}, errors.New("workspace is not available for repository additions")
	}
	// A retried request key must not provision into a workspace whose
	// deletion began: that would recreate worktrees cleanup is removing.
	if c.State == "deleting" || c.State == "deleted" || m.finishingDeletion[id] {
		return Collection{}, errors.New("workspace was deleted or cleanup is in progress")
	}
	if strings.TrimSpace(key) == "" || len(key) > 128 || len(specs) == 0 || len(specs) > 64 {
		return Collection{}, errors.New("request key and repositories required")
	}
	data, _ := json.Marshal(specs)
	hash := sha256.Sum256(data)
	fingerprint := hex.EncodeToString(hash[:])
	if previous, ok := c.AddRequests[key]; ok {
		if previous != fingerprint {
			return Collection{}, errors.New("request key already used for different repositories")
		}
		if c.State == "ready" {
			return c, nil
		}
		return m.provision(ctx, c)
	}
	if c.State != "ready" {
		resumed, err := m.resumeSetup(ctx, c)
		if err != nil {
			return resumed, err
		}
		c = resumed
	}
	var err error
	c, err = m.refreshStandaloneLocked(ctx, c)
	if err != nil {
		return Collection{}, err
	}
	if ensure {
		remaining := make([]MemberSpec, 0, len(specs))
		for _, spec := range specs {
			found := false
			for _, member := range c.Members {
				if member.RepositoryID != spec.RepositoryID {
					continue
				}
				if err := m.validate(ctx, member); err != nil {
					return Collection{}, fmt.Errorf("repository %q is registered but its checkout is unavailable: %w", member.Name, err)
				}
				found = true
				break
			}
			if !found {
				remaining = append(remaining, spec)
			}
		}
		specs = remaining
	}
	if len(c.Members)+len(specs) > maxMembers {
		return Collection{}, fmt.Errorf("a workspace holds at most %d repositories; this one has %d, so %d more do not fit", maxMembers, len(c.Members), len(specs))
	}
	if len(c.AddRequests) >= maxAddRequests {
		return Collection{}, fmt.Errorf("this workspace reached its limit of %d repository additions; start a new workspace for more", maxAddRequests)
	}
	c, err = m.planMembers(ctx, c, specs)
	if err != nil {
		return Collection{}, err
	}
	c.AddRequests[key] = fingerprint
	c.State = "creating"
	c.Version = 4
	if err = m.save(c); err != nil {
		return Collection{}, err
	}
	return m.provision(ctx, c)
}

const (
	maxMembers     = 64
	maxAddRequests = 128
)

// SetupUnfinished reports a workspace whose own setup (creation or an earlier
// repository addition) failed or was interrupted, and still cannot finish.
type SetupUnfinished struct {
	Cause error
}

func (e *SetupUnfinished) Error() string {
	return fmt.Sprintf("this workspace's setup did not finish and retrying it failed: %v. Remove the repository it names from the workspace, then try again", e.Cause)
}

func (e *SetupUnfinished) Unwrap() error { return e.Cause }

// resumeSetup finishes the pinned plan of a workspace left "failed" or
// "creating" before anything new is planned into it. The caller holds m.mu,
// and every provisioning runs under it, so "creating" here means a Runner
// stopped mid-setup, never a setup still running. Worktrees already made are
// validated, never recreated (provision).
func (m *Manager) resumeSetup(ctx context.Context, c Collection) (Collection, error) {
	if c.State != "failed" && c.State != "creating" {
		return Collection{}, fmt.Errorf("workspace is %s and cannot take repositories", c.State)
	}
	resumed, err := m.provision(ctx, c)
	if err != nil {
		return resumed, &SetupUnfinished{Cause: err}
	}
	return resumed, nil
}

func (m *Manager) planMembers(ctx context.Context, c Collection, specs []MemberSpec) (Collection, error) {
	names, branches := map[string]bool{}, map[string]bool{}
	for _, member := range c.Members {
		names[strings.ToLower(member.Name)] = true
		branches[member.CommonDir+"\x00"+member.Branch] = true
	}
	for _, s := range specs {
		if s.BaseRef == "" {
			s.BaseRef = "HEAD"
		}
		if len(s.BaseRef) > 1024 || len(s.Branch) > 256 {
			return Collection{}, errors.New("base ref or branch exceeds collection limits")
		}
		m.reopenLocked(ctx, s.RepositoryID)
		r, ok := m.repos[s.RepositoryID]
		if !ok {
			return Collection{}, fmt.Errorf("unknown repository %q", s.RepositoryID)
		}
		if r.Unavailable != "" {
			return Collection{}, fmt.Errorf("repository %q is unavailable: %s", s.RepositoryID, r.Unavailable)
		}
		if s.Name == "" {
			s.Name = r.Name
			if s.Name == "" {
				s.Name = r.ID
			}
			if names[strings.ToLower(s.Name)] {
				base := s.Name
				for suffix := 2; names[strings.ToLower(s.Name)]; suffix++ {
					s.Name = fmt.Sprintf("%s-%d", base, suffix)
				}
			}
		}
		if !component.MatchString(s.Name) || names[strings.ToLower(s.Name)] {
			return Collection{}, errors.New("worktree names must be unique safe path components (case insensitive)")
		}
		names[strings.ToLower(s.Name)] = true
		implicitBranch := s.Branch == ""
		if implicitBranch {
			s.Branch = c.Branch()
			if branches[m.common[r.ID]+"\x00"+s.Branch] {
				s.Branch += "-" + s.Name
			}
		}
		if _, err := m.git(ctx, r.Path, "check-ref-format", "refs/heads/"+s.Branch); err != nil {
			return Collection{}, fmt.Errorf("invalid branch: %w", err)
		}
		branchKey := m.common[r.ID] + "\x00" + s.Branch
		if branches[branchKey] {
			return Collection{}, errors.New("two worktrees cannot own the same branch")
		}
		var reuseTip string
		for suffix, base := 2, s.Branch; ; suffix++ {
			inUse, err := m.branchInUse(ctx, r, s.Branch)
			if err != nil {
				return Collection{}, err
			}
			exists, err := m.branchExists(ctx, r.Path, s.Branch)
			if err != nil {
				return Collection{}, err
			}
			if !branches[branchKey] && !inUse {
				if !exists {
					break
				}
				if s.BaseRef == "HEAD" && m.deletedWorkspaceOwnedBranch(r, s.Branch) {
					reuseTip, err = m.git(ctx, r.Path, "rev-parse", "--verify", "refs/heads/"+s.Branch)
					if err != nil {
						return Collection{}, err
					}
					break
				}
			}
			if !implicitBranch || c.State != "ready" {
				return Collection{}, &BranchConflict{RepositoryID: r.ID, RepositoryName: r.Name}
			}
			s.Branch = fmt.Sprintf("%s-%d", base, suffix)
			branchKey = m.common[r.ID] + "\x00" + s.Branch
		}
		branches[branchKey] = true
		// No explicit base: origin's default branch as last fetched (base.go),
		// never the source copy's own stale branch or the checkout's current one.
		var commit string
		if s.BaseRef == "HEAD" {
			base, err := m.resolveDefaultBase(ctx, r.Path)
			if err != nil {
				return Collection{}, fmt.Errorf("%s: %w", s.Name, err)
			}
			s.BaseRef, commit = base.Ref, base.Commit
			if reuseTip != "" {
				commit, err = m.git(ctx, r.Path, "merge-base", reuseTip, base.Commit)
				if err != nil {
					return Collection{}, fmt.Errorf("comparison base for resumed branch %s: %w", s.Branch, err)
				}
			}
		} else {
			var err error
			commit, err = m.git(ctx, r.Path, "rev-parse", "--verify", "--end-of-options", s.BaseRef+"^{commit}")
			if err != nil {
				return Collection{}, fmt.Errorf("base ref for %s: %w", s.Name, err)
			}
		}
		c.Members = append(c.Members, Member{MemberSpec: s, Path: filepath.Join(c.Root, s.Name), BaseCommit: commit, CommonDir: m.common[r.ID], ReuseTip: reuseTip})
	}
	return c, nil
}

func (m *Manager) provision(ctx context.Context, c Collection) (Collection, error) {
	c.State, c.Error = "creating", ""
	fail := func(err error) (Collection, error) {
		c.State, c.Error = "failed", err.Error()
		return clone(c), errors.Join(err, m.save(c))
	}
	if err := os.MkdirAll(c.Root, 0700); err != nil {
		return fail(err)
	}
	if err := validateRoot(c.Root); err != nil {
		return fail(err)
	}
	for i := range c.Members {
		member := &c.Members[i]
		if member.Standalone {
			if err := m.validate(ctx, *member); err != nil {
				return fail(err)
			}
			continue
		}
		// Additions and their retries only provision pending work. Acquire
		// independently verifies every member before a session can attach.
		if member.Ready && len(c.AddRequests) != 0 {
			continue
		}
		m.reopenLocked(ctx, member.RepositoryID)
		r, ok := m.repos[member.RepositoryID]
		if !ok || m.common[r.ID] != member.CommonDir {
			return fail(fmt.Errorf("repository %q: expected Git source %q is unavailable or changed", member.Name, member.CommonDir))
		}
		checkoutTip := member.BaseCommit
		if member.ReuseTip != "" {
			checkoutTip = member.ReuseTip
		}
		_, err := os.Lstat(member.Path)
		if errors.Is(err, os.ErrNotExist) {
			if member.Ready {
				return fail(errors.New("previously provisioned worktree is missing; refusing to recreate it"))
			}
			if member.ReuseTip != "" {
				tip, tipErr := m.git(ctx, r.Path, "rev-parse", "--verify", "refs/heads/"+member.Branch)
				if tipErr != nil || tip != checkoutTip {
					return fail(errors.New("local branch changed during workspace preparation"))
				}
				_, err = m.git(ctx, r.Path, "worktree", "add", "--", member.Path, member.Branch)
			} else {
				_, err = m.git(ctx, r.Path, "worktree", "add", "-b", member.Branch, "--", member.Path, member.BaseCommit)
			}
		}
		if err != nil {
			return fail(err)
		}
		if err = m.validate(ctx, *member); err != nil {
			return fail(err)
		}
		if !member.Ready {
			head, err := m.git(ctx, member.Path, "rev-parse", "HEAD")
			if err != nil || head != checkoutTip {
				return fail(errors.New("unfinished worktree no longer matches its pinned checkout; preserve it for inspection"))
			}
			branch, err := m.git(ctx, member.Path, "symbolic-ref", "--short", "HEAD")
			if err != nil || branch != member.Branch {
				return fail(errors.New("unfinished worktree has a different branch; preserve it for inspection"))
			}
		}
		member.Ready = true
		if err = m.save(c); err != nil {
			return fail(err)
		}
	}
	c.State = "ready"
	if err := m.save(c); err != nil {
		return clone(c), err
	}
	m.syncInstructionsLink(c)
	return clone(c), nil
}

func validateRoot(root string) error {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil || resolved != root {
		return errors.New("collection root moved or replaced by a symlink")
	}
	return nil
}

func (m *Manager) validate(ctx context.Context, member Member) error {
	path, err := filepath.EvalSymlinks(member.Path)
	if err != nil || path != member.Path {
		return errors.New("worktree moved or replaced by a symlink")
	}
	top, err := m.git(ctx, member.Path, "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("cannot verify worktree root: %w", err)
	}
	if top != member.Path {
		return fmt.Errorf("member is not the expected worktree root: Git reported %q, expected %q", top, member.Path)
	}
	common, err := m.git(ctx, member.Path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil || common != member.CommonDir {
		return errors.New("worktree belongs to a different repository")
	}
	if member.Standalone {
		origin, _ := m.git(ctx, member.Path, "config", "--get", "remote.origin.url")
		if gitidentity.Repository(common, origin) != member.StandaloneIdentity {
			return errors.New("standalone checkout belongs to a different repository")
		}
		if common != filepath.Join(member.Path, ".git") || !m.standaloneRoot(ctx, member.Path) {
			return errors.New("standalone checkout no longer owns its Git directory")
		}
		return nil
	}
	// Verify Git's registration too, rather than trusting a copied .git file.
	gitdir, err := m.git(ctx, member.Path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	link, err := os.ReadFile(filepath.Join(gitdir, "gitdir"))
	if err != nil {
		return errors.New("worktree registration does not match its path")
	}
	// Git records the checkout by an absolute path, or by one relative to
	// this folder (worktree.useRelativePaths, Git 2.48).
	registered := strings.TrimSpace(string(link))
	if !filepath.IsAbs(registered) {
		registered = filepath.Join(gitdir, registered)
	}
	if registered != filepath.Join(member.Path, ".git") {
		// Relative, it may cross a symbolic link the member's own path resolved.
		if resolved, err := filepath.EvalSymlinks(registered); err != nil || resolved != filepath.Join(member.Path, ".git") {
			return errors.New("worktree registration does not match its path")
		}
	}
	return nil
}

// Acquire records one of the workspace's sessions. Active must include both
// its agent and surviving managed commands. It is called under the manager lock
// and must not call the manager. Failed startups must Release their reservation.
func (m *Manager) Acquire(ctx context.Context, id, owner string, active func(string) bool) (Collection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return Collection{}, os.ErrNotExist
	}
	if m.closed || c.State != "ready" || owner == "" {
		return Collection{}, errors.New("collection is not available for attachment")
	}
	if c.OwnershipUncertain {
		return Collection{}, errors.New("collection has unreconciled ownership from a previous Runner; verify its agent and commands have stopped before reconciliation")
	}
	var err error
	c, err = m.refreshStandaloneLocked(ctx, c)
	if err != nil {
		return Collection{}, err
	}
	c = clone(c)
	owners := []string{}
	found := false
	for _, previous := range c.OwnerExecutionIDs {
		if active(previous) {
			owners = append(owners, previous)
			found = found || previous == owner
		}
	}
	if !found {
		owners = append(owners, owner)
	}
	if len(owners) > 64 {
		return Collection{}, errors.New("workspace session capacity exceeded")
	}
	for _, member := range c.Members {
		m.reopenLocked(ctx, member.RepositoryID)
		if !member.Standalone && m.common[member.RepositoryID] != member.CommonDir {
			return Collection{}, fmt.Errorf("repository %q: expected Git source %q is unavailable or changed", member.Name, member.CommonDir)
		}
		if err := m.validate(ctx, member); err != nil {
			return Collection{}, fmt.Errorf("repository %q: %w", member.Name, err)
		}
	}
	c.OwnerExecutionIDs = owners
	c.syncOwners()
	if err := m.save(c); err != nil {
		return Collection{}, err
	}
	return clone(c), nil
}
func (m *Manager) Release(id, owner string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("collection manager closed")
	}
	c, ok := m.items[id]
	if !ok {
		return os.ErrNotExist
	}
	if c.OwnershipUncertain {
		return nil
	}
	c = clone(c)
	owners := []string{}
	for _, value := range c.OwnerExecutionIDs {
		if value != owner {
			owners = append(owners, value)
		}
	}
	c.OwnerExecutionIDs = owners
	c.syncOwners()
	return m.save(c)
}

// ErrOwnerActive refuses archiving while an owning agent or command still
// runs; a stopped agent can take a moment to be inactive, so callers retry.
var ErrOwnerActive = errors.New("cannot archive a collection with an active agent or command")

func (m *Manager) Archive(id string, active func(string) bool) (Collection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return Collection{}, os.ErrNotExist
	}
	if m.closed {
		return Collection{}, errors.New("collection manager closed")
	}
	if c.State == "deleting" || c.State == "deleted" {
		return Collection{}, errors.New("workspace is being deleted or has been deleted")
	}
	if c.OwnershipUncertain {
		return Collection{}, errors.New("workspace ownership must be reconciled")
	}
	for _, owner := range c.OwnerExecutionIDs {
		if active(owner) {
			return Collection{}, ErrOwnerActive
		}
	}
	if c.State != "archived" {
		c.ArchiveReceipt = commands.ID()
	}
	c.State = "archived"
	c.OwnerExecutionIDs = nil
	c.syncOwners()
	if err := m.save(c); err != nil {
		return Collection{}, err
	}
	return clone(c), nil
}

// Reconcile is explicit operator attestation, not process detection. It only
// resolves a previous Runner's uncertain owner, with an exact compare-and-set.
// The caller must establish that both the agent and its commands have stopped.
func (m *Manager) Reconcile(id, expectedOwner, reason string, processesStopped bool) (Collection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return Collection{}, os.ErrNotExist
	}
	if m.closed || !c.OwnershipUncertain || expectedOwner == "" || c.OwnerExecutionID != expectedOwner {
		return Collection{}, errors.New("uncertain collection owner does not match")
	}
	if !processesStopped || strings.TrimSpace(reason) == "" || len(reason) > 1024 {
		return Collection{}, errors.New("explicit stopped-process attestation and reconciliation reason required")
	}
	c.LastOwnershipResolution = expectedOwner + ": " + reason
	c = clone(c)
	c.OwnerExecutionIDs = c.OwnerExecutionIDs[1:]
	m.settleLocked(&c)
	if err := m.save(c); err != nil {
		return Collection{}, err
	}
	return clone(c), nil
}

// UncertainOwners are the workspace's sessions a previous Runner recorded and
// this one did not re-attach: nothing confirms their processes stopped.
func (m *Manager) UncertainOwners(id string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return nil, os.ErrNotExist
	}
	if !c.OwnershipUncertain {
		return nil, nil
	}
	var owners []string
	for _, owner := range c.OwnerExecutionIDs {
		if !m.adopted[owner] {
			owners = append(owners, owner)
		}
	}
	return owners, nil
}

// ResolveOwner settles one uncertain owner, in any order: the Runner checked
// that its processes are gone, stopped them, or the person said they had
// stopped (resolution says which). Unlike Reconcile it needs no particular
// owner first; it still only resolves an owner that is uncertain.
func (m *Manager) ResolveOwner(id, owner, resolution string) (Collection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return Collection{}, os.ErrNotExist
	}
	if m.closed {
		return Collection{}, errors.New("collection manager closed")
	}
	if strings.TrimSpace(resolution) == "" || len(resolution) > 1024 {
		return Collection{}, errors.New("a resolution is required")
	}
	if !c.OwnershipUncertain || m.adopted[owner] || !slices.Contains(c.OwnerExecutionIDs, owner) {
		return Collection{}, errors.New("that session's ownership is not unconfirmed")
	}
	c = clone(c)
	c.LastOwnershipResolution = owner + ": " + resolution
	c.OwnerExecutionIDs = slices.DeleteFunc(c.OwnerExecutionIDs, func(value string) bool { return value == owner })
	m.settleLocked(&c)
	if err := m.save(c); err != nil {
		return Collection{}, err
	}
	return clone(c), nil
}

// Adopted records that owner's live agent was re-attached by this Runner. Its
// ownership is certain again; previous owners nobody adopted stay uncertain
// and are ordered first, which is the owner Reconcile resolves next.
func (m *Manager) Adopted(id, owner string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return os.ErrNotExist
	}
	if m.closed {
		return errors.New("collection manager closed")
	}
	if m.adopted == nil {
		m.adopted = map[string]bool{}
	}
	m.adopted[owner] = true
	if !c.OwnershipUncertain {
		return nil
	}
	c = clone(c)
	m.settleLocked(&c)
	return m.save(c)
}

// settleLocked orders unadopted owners first and keeps ownership uncertain only
// while one of them remains.
func (m *Manager) settleLocked(c *Collection) {
	var uncertain, certain []string
	for _, owner := range c.OwnerExecutionIDs {
		if m.adopted[owner] {
			certain = append(certain, owner)
		} else {
			uncertain = append(uncertain, owner)
		}
	}
	c.OwnerExecutionIDs = append(uncertain, certain...)
	c.OwnershipUncertain = len(uncertain) > 0
	c.syncOwners()
}

func (m *Manager) Close() error {
	m.cancel()
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	m.mu.Unlock()
	m.deletionWorkers.Wait()
	return m.lock.Release()
}

func (m *Manager) save(c Collection) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > 1<<20 {
		return errors.New("collection record exceeds 1 MiB")
	}
	dir := filepath.Join(m.root, ".lazybox-collections", "records")
	f, err := os.CreateTemp(dir, ".record-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err = errors.Join(err, closeErr); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, c.ID+".json")); err != nil {
		return err
	}
	m.recordsMu.Lock()
	m.items[c.ID] = clone(c)
	m.recordsMu.Unlock()
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// capOutput bounds subprocess output without stopping the pipe reader.
type capOutput struct{ data []byte }

func (b *capOutput) Write(p []byte) (int, error) {
	n := len(p)
	const limit = 64 << 10
	if len(p) >= limit {
		b.data = append(b.data[:0], p[len(p)-limit:]...)
	} else {
		if len(b.data)+len(p) > limit {
			b.data = b.data[len(b.data)+len(p)-limit:]
		}
		b.data = append(b.data, p...)
	}
	return n, nil
}
func (m *Manager) git(ctx context.Context, path string, args ...string) (string, error) {
	var out capOutput
	if err := m.gitOutput(ctx, path, &out, args...); err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out.data)), nil
}

func (m *Manager) gitOutput(ctx context.Context, path string, stdout io.Writer, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	stop := context.AfterFunc(m.ctx, cancel)
	defer stop()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", path}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	for _, e := range os.Environ() {
		key, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(key, "GIT_") {
			continue
		}
		cmd.Env = append(cmd.Env, e)
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0")
	var stderr capOutput
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git %s: %w: %s", args[0], errors.Join(err, ctx.Err()), strings.TrimSpace(string(stderr.data)))
	}
	return nil
}

// branchInUse covers workspaces whose Git checkout is missing or pending,
// as well as branches checked out outside Lazybox.
func (m *Manager) branchInUse(ctx context.Context, repo Repository, branch string) (bool, error) {
	for _, workspace := range m.items {
		if workspace.State == "deleted" {
			continue
		}
		for _, member := range workspace.Members {
			if member.CommonDir == m.common[repo.ID] && member.Branch == branch {
				return true, nil
			}
		}
	}
	field := worktreeField{want: "branch refs/heads/" + branch}
	err := m.gitOutput(ctx, repo.Path, &field, "worktree", "list", "--porcelain", "-z")
	return field.found, err
}

// Only a previously provisioned member authorizes resuming a local branch.
func (m *Manager) deletedWorkspaceOwnedBranch(repo Repository, branch string) bool {
	for _, workspace := range m.items {
		if workspace.State != "deleted" {
			continue
		}
		for _, member := range workspace.Members {
			if member.Ready && member.CommonDir == m.common[repo.ID] && member.Branch == branch {
				return true
			}
		}
	}
	return false
}

func (m *Manager) branchExists(ctx context.Context, repo, branch string) (bool, error) {
	// for-each-ref exits successfully for an absent ref, so genuine Git errors
	// cannot be mistaken for permission to create a branch.
	refs, err := m.git(ctx, repo, "for-each-ref", "--format=%(refname)", "refs/heads/"+branch)
	if err != nil {
		return false, err
	}
	for _, ref := range strings.Split(refs, "\n") {
		if ref == "refs/heads/"+branch {
			return true, nil
		}
	}
	return false, nil
}

func folderName(name string) string {
	parts := strings.Fields(strings.ToLower(strings.TrimSpace(name)))
	return strings.Join(parts, "-")
}
func validRoot(root string, c Collection) bool {
	if c.Version >= 4 {
		return component.MatchString(c.Slug) && c.Root == filepath.Join(root, c.Slug)
	}
	if c.Version == 1 || c.LegacyRoot {
		return c.Root == filepath.Join(root, c.ID)
	}
	name := folderName(c.Name)
	return component.MatchString(name) && c.Root == filepath.Join(root, name)
}

// Rename edits presentation only. Slug, paths, branches, retry identity and owners stay fixed.
func (m *Manager) Rename(id, name string) (Collection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return Collection{}, os.ErrNotExist
	}
	name = strings.TrimSpace(name)
	if m.closed || name == "" || len(name) > maxNameBytes || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return Collection{}, errors.New("valid workspace name required")
	}
	c = clone(c)
	c.Name = name
	c.syncOwners()
	if err := m.save(c); err != nil {
		return Collection{}, err
	}
	return clone(c), nil
}

// SetWorkflowReviewSchedule persists the workspace owner's recurring review choice.
func (m *Manager) SetWorkflowReviewSchedule(id string, hourly bool) (Collection, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.items[id]
	if !ok {
		return Collection{}, os.ErrNotExist
	}
	if m.closed {
		return Collection{}, errors.New("workspace manager closed")
	}
	c = clone(c)
	c.HourlyWorkflowReview = hourly
	if err := m.save(c); err != nil {
		return Collection{}, err
	}
	return c, nil
}

// BranchConflict identifies the repository that owns a conflicting branch.
type BranchConflict struct {
	RepositoryID, RepositoryName string
}

func (e *BranchConflict) Error() string { return ErrBranchExists.Error() }
func (e *BranchConflict) Unwrap() error { return ErrBranchExists }

// DeleteLocalBranch removes a merged local branch. Git guards active worktrees.
func (m *Manager) DeleteLocalBranch(ctx context.Context, id, branch string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reopenLocked(ctx, id)
	r, ok := m.repos[id]
	if !ok || r.Unavailable != "" {
		return errors.New("repository unavailable")
	}
	if branch == "" || strings.HasPrefix(branch, "-") {
		return errors.New("invalid branch name")
	}
	if _, err := m.git(ctx, r.Path, "check-ref-format", "refs/heads/"+branch); err != nil {
		return err
	}
	_, err := m.git(ctx, r.Path, "branch", "-d", "--", branch)
	return err
}

// BranchFree reports whether a new workspace branch of this name would be a
// fresh branch of the repository: no local branch has it, and no workspace
// owns it, not even a deleted one whose branch a new workspace would resume.
func (m *Manager) BranchFree(ctx context.Context, repositoryID, branch string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.repos[repositoryID]
	if !ok || r.Unavailable != "" {
		return false, errors.New("repository unavailable")
	}
	if branch == "" || strings.HasPrefix(branch, "-") {
		return false, errors.New("invalid branch name")
	}
	if _, err := m.git(ctx, r.Path, "check-ref-format", "refs/heads/"+branch); err != nil {
		return false, err
	}
	for _, workspace := range m.items {
		for _, member := range workspace.Members {
			if member.CommonDir == m.common[r.ID] && member.Branch == branch {
				return false, nil
			}
		}
	}
	if inUse, err := m.branchInUse(ctx, r, branch); err != nil || inUse {
		return false, err
	}
	exists, err := m.branchExists(ctx, r.Path, branch)
	return !exists, err
}
