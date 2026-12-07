package collections

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/gitidentity"
)

// Where workspace sources live (WORKSPACES.md). A workspace's checkouts are
// Git worktrees: their history, refs and per-checkout state live in the source
// copy they were made from. A source copy outside the Runner's state is a
// single folder something else can delete, and every workspace made from it
// then breaks at once. So a bare source copy outside the state (an older
// Lazybox's clone, say) is adopted: Lazybox makes its own copy inside the
// state and moves every workspace checkout over to it, files untouched. A
// person's own checkout registered by folder stays theirs: it is their home,
// and their branches live there (Home checkouts).

// Adoption is one source copy moved into the Runner's state, or why not.
type Adoption struct {
	ID, From, To string
	// Members is how many workspace checkouts now use To.
	Members int
	Err     error
}

func (a Adoption) String() string {
	if a.Err != nil {
		return fmt.Sprintf("repository %s: kept its source copy at %s: %v", a.ID, a.From, a.Err)
	}
	return fmt.Sprintf("repository %s: source copy adopted from %s into %s; %d workspace checkouts moved", a.ID, a.From, a.To, a.Members)
}

// SetSourcesRoot names the Runner's own folder for source copies
// (<state>/repositories): a bare copy registered outside it is adopted.
func (m *Manager) SetSourcesRoot(root string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sourcesRoot = root
}

// AdoptOutsideSources adopts every bare source copy registered outside root
// into it (adoptLocked). It runs when the Runner starts; registering a new
// one adopts it too (registerRepository). Each adoption is all or nothing.
func (m *Manager) AdoptOutsideSources(ctx context.Context) []Adoption {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.repos))
	for id := range m.repos {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var done []Adoption
	for _, id := range ids {
		if !m.adoptable(ctx, id) {
			continue
		}
		done = append(done, m.adoptLocked(ctx, id))
	}
	return done
}

// adoptable: a bare source copy, outside the Runner's own folder, of a GitHub
// repository (its identity does not depend on where the copy is), that the
// Runner's configuration does not name. The caller holds m.mu.
func (m *Manager) adoptable(ctx context.Context, id string) bool {
	r := m.repos[id]
	if m.sourcesRoot == "" || r.Unavailable != "" || m.configured[id] || gitidentity.GitHubName(r.SourceURL) == "" {
		return false
	}
	root, err := filepath.EvalSymlinks(m.sourcesRoot)
	if err != nil || within(root, r.Path) {
		return false
	}
	bare, err := m.git(ctx, r.Path, "rev-parse", "--is-bare-repository")
	return err == nil && bare == "true"
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// checkoutMove is one workspace checkout to move to the adopted copy.
type checkoutMove struct {
	collection string
	member     int
	// oldAdmin is the checkout's administrative folder in the old copy; empty
	// for a member whose folder is gone (only its record changes).
	oldAdmin, newAdmin string
	link               []byte
}

// adoptLocked copies the source copy id names into the Runner's folder and
// moves the workspace checkouts made from it there. It changes nothing when
// anything would be lost or is busy. The caller holds m.mu.
func (m *Manager) adoptLocked(ctx context.Context, id string) Adoption {
	r := m.repos[id]
	old := m.common[id]
	root, err := filepath.EvalSymlinks(m.sourcesRoot)
	if err != nil {
		return Adoption{ID: id, From: old, Err: err}
	}
	dest := filepath.Join(root, id, "source.git")
	result := Adoption{ID: id, From: old, To: dest}
	fail := func(err error) Adoption { result.Err = err; return result }

	// Plan first: every checkout made from this copy must be movable.
	var moves []checkoutMove
	ids := make([]string, 0, len(m.items))
	for cid := range m.items {
		ids = append(ids, cid)
	}
	sort.Strings(ids)
	for _, cid := range ids {
		c := m.items[cid]
		if c.State == "deleted" {
			continue
		}
		for i, member := range c.Members {
			if member.CommonDir != old {
				continue
			}
			move := checkoutMove{collection: cid, member: i}
			if _, err := os.Lstat(member.Path); errors.Is(err, os.ErrNotExist) {
				moves = append(moves, move)
				continue
			}
			admin, link, err := worktreeAdmin(member.Path, old)
			if err != nil {
				return fail(fmt.Errorf("%s / %s: %w", c.Name, member.Name, err))
			}
			// Git is at work in it (an agent's commit, say): adopt at a later start.
			if _, err := os.Lstat(filepath.Join(admin, "index.lock")); err == nil {
				return fail(fmt.Errorf("%s / %s: Git is busy in this checkout; it moves at the next start", c.Name, member.Name))
			}
			move.oldAdmin, move.link = admin, link
			moves = append(moves, move)
		}
	}

	// Lazybox's own copy: every object, every ref.
	created := false
	if info, err := os.Lstat(dest); err == nil {
		if !info.IsDir() || !ownedCopy(dest, id) {
			return fail(errors.New("the Runner's folder for this copy holds something else; nothing was moved"))
		}
		// An adoption a crash cut short: bring its copy up to date and go on.
		if _, err := m.git(ctx, dest, "fetch", "--quiet", "--no-tags", "--update-head-ok", old, "+refs/*:refs/*"); err != nil {
			return fail(fmt.Errorf("could not copy every ref: %w", err))
		}
		if err := sameRefs(ctx, m, old, dest); err != nil {
			return fail(err)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return fail(err)
		}
		tmp := dest + ".adopting-" + randomSuffix()
		defer os.RemoveAll(tmp)
		// --local copies the objects folder whole: what a checkout staged but
		// never committed survives, so its index is kept as it is.
		if _, err := m.git(ctx, filepath.Dir(dest), "clone", "--bare", "--local", "--quiet", "--", old, tmp); err != nil {
			return fail(fmt.Errorf("could not copy the source: %w", err))
		}
		if _, err := m.git(ctx, tmp, "fetch", "--quiet", "--no-tags", old, "+refs/*:refs/*"); err != nil {
			return fail(fmt.Errorf("could not copy every ref: %w", err))
		}
		origin, _ := m.git(ctx, old, "config", "--get", "remote.origin.url")
		if origin == "" {
			origin = r.SourceURL + ".git"
		}
		if _, err := m.git(ctx, tmp, "config", "remote.origin.url", origin); err != nil {
			return fail(err)
		}
		if specs, _ := m.git(ctx, old, "config", "--get-all", "remote.origin.fetch"); specs != "" {
			_, _ = m.git(ctx, tmp, "config", "--unset-all", "remote.origin.fetch")
			for _, spec := range strings.Split(specs, "\n") {
				if _, err := m.git(ctx, tmp, "config", "--add", "remote.origin.fetch", spec); err != nil {
					return fail(err)
				}
			}
		}
		if err := sameRefs(ctx, m, old, tmp); err != nil {
			return fail(err)
		}
		if err := writeOwnership(tmp, dest, r); err != nil {
			return fail(err)
		}
		if err := os.Rename(tmp, dest); err != nil {
			return fail(err)
		}
		created = true
	} else {
		return fail(err)
	}
	newCommon, err := filepath.EvalSymlinks(dest)
	if err != nil {
		return fail(err)
	}
	undoCopy := func() {
		if created {
			_ = os.RemoveAll(dest)
		}
	}

	// Move the checkouts: a copy of each one's administrative folder in the
	// new copy, then its .git link. Undone in full if one fails.
	var moved []checkoutMove
	undo := func() {
		for _, move := range moved {
			c := m.items[move.collection]
			_ = os.WriteFile(filepath.Join(c.Members[move.member].Path, ".git"), move.link, 0o644)
			_ = os.RemoveAll(move.newAdmin)
		}
		undoCopy()
	}
	updated := map[string]Collection{}
	for _, move := range moves {
		c, ok := updated[move.collection]
		if !ok {
			c = clone(m.items[move.collection])
		}
		member := c.Members[move.member]
		if move.oldAdmin != "" {
			move.newAdmin = freeAdmin(newCommon, filepath.Base(move.oldAdmin))
			if err := copyTree(move.oldAdmin, move.newAdmin); err != nil {
				undo()
				return fail(fmt.Errorf("%s / %s: %w", c.Name, member.Name, err))
			}
			if err := os.WriteFile(filepath.Join(move.newAdmin, "gitdir"), []byte(filepath.Join(member.Path, ".git")+"\n"), 0o644); err != nil {
				undo()
				return fail(err)
			}
			if err := os.WriteFile(filepath.Join(move.newAdmin, "commondir"), []byte("../..\n"), 0o644); err != nil {
				undo()
				return fail(err)
			}
			if err := os.WriteFile(filepath.Join(member.Path, ".git"), []byte("gitdir: "+move.newAdmin+"\n"), 0o644); err != nil {
				undo()
				return fail(err)
			}
			moved = append(moved, move)
		}
		member.CommonDir = newCommon
		if move.oldAdmin != "" {
			if err := m.validate(ctx, member); err != nil {
				undo()
				return fail(fmt.Errorf("%s / %s: did not validate in the adopted copy: %w", c.Name, member.Name, err))
			}
			if _, err := m.git(ctx, member.Path, "status", "--porcelain"); err != nil {
				undo()
				return fail(fmt.Errorf("%s / %s: Git cannot read it in the adopted copy: %w", c.Name, member.Name, err))
			}
		}
		c.Members[move.member] = member
		updated[move.collection] = c
	}

	// Records last: the checkouts first, then the registration.
	saved := []Collection{}
	for cid, c := range updated {
		if err := m.save(c); err != nil {
			for _, previous := range saved {
				_ = m.save(restoredRecord(m.items[previous.ID], newCommon, old))
			}
			undo()
			return fail(err)
		}
		saved = append(saved, m.items[cid])
	}
	r.Path = newCommon
	list := []Repository{r}
	for _, other := range m.repos {
		if other.ID != id {
			list = append(list, other)
		}
	}
	if err := m.saveRepositories(list); err != nil {
		for _, c := range saved {
			_ = m.save(restoredRecord(m.items[c.ID], newCommon, old))
		}
		undo()
		return fail(err)
	}
	m.repos[id] = r
	m.common[id] = newCommon
	result.To, result.Members = newCommon, len(moves)
	return result
}

// restoredRecord is c with its members on the adopted copy back on the old one.
func restoredRecord(c Collection, adopted, old string) Collection {
	c = clone(c)
	for i := range c.Members {
		if c.Members[i].CommonDir == adopted {
			c.Members[i].CommonDir = old
		}
	}
	return c
}

// worktreeAdmin is the administrative folder of the worktree at path, which
// must be a worktree of common (its .git a file naming common/worktrees/<n>),
// and the link's content as it is.
func worktreeAdmin(path, common string) (string, []byte, error) {
	link := filepath.Join(path, ".git")
	info, err := os.Lstat(link)
	if err != nil || !info.Mode().IsRegular() {
		return "", nil, errors.New("its checkout is not a worktree of the source copy")
	}
	data, err := os.ReadFile(link)
	if err != nil {
		return "", nil, err
	}
	admin, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
	if !ok {
		return "", nil, errors.New("its checkout's .git names no Git folder")
	}
	admin = strings.TrimSpace(admin)
	if !filepath.IsAbs(admin) {
		admin = filepath.Join(path, admin)
	}
	resolved, err := filepath.EvalSymlinks(admin)
	if err != nil {
		return "", nil, errors.New("its checkout's Git folder in the source copy is gone")
	}
	if filepath.Dir(resolved) != filepath.Join(common, "worktrees") {
		return "", nil, errors.New("its checkout is a worktree of another repository")
	}
	return resolved, data, nil
}

// sameRefs fails unless every ref of old names the same object in copy.
func sameRefs(ctx context.Context, m *Manager, old, copy string) error {
	list := func(dir string) (map[string]string, error) {
		out, err := m.git(ctx, dir, "for-each-ref", "--format=%(objectname) %(refname)")
		if err != nil {
			return nil, err
		}
		refs := map[string]string{}
		for _, line := range strings.Split(out, "\n") {
			if sha, ref, ok := strings.Cut(line, " "); ok {
				refs[ref] = sha
			}
		}
		return refs, nil
	}
	want, err := list(old)
	if err != nil {
		return err
	}
	got, err := list(copy)
	if err != nil {
		return err
	}
	for ref, sha := range want {
		if got[ref] != sha {
			return fmt.Errorf("the copy lacks %s: nothing was moved", ref)
		}
	}
	return nil
}

// The ownership record of a source copy Lazybox made, as the importer writes
// it (repositories/import.go): the registration, naming the copy's own path.
// The importer then refreshes an adopted copy as one it imported.
const ownershipRecord = "lazybox-source.json"

func writeOwnership(dir, dest string, r Repository) error {
	data, err := json.Marshal(Repository{ID: r.ID, Name: r.Name, Path: dest, SourceURL: r.SourceURL, GitHubID: r.GitHubID})
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ownershipRecord), data, 0o600)
}

func ownedCopy(dir, id string) bool {
	info, err := os.Lstat(filepath.Join(dir, ownershipRecord))
	if err != nil || !info.Mode().IsRegular() || info.Size() > 8192 {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, ownershipRecord))
	var saved Repository
	return err == nil && json.Unmarshal(data, &saved) == nil && saved.ID == id && saved.Path == dir
}

// freeAdmin is a worktrees/<name> folder of common nothing uses yet.
func freeAdmin(common, name string) string {
	path := filepath.Join(common, "worktrees", name)
	for n := 1; ; n++ {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}
		path = filepath.Join(common, "worktrees", fmt.Sprintf("%s%d", name, n))
	}
}

// copyTree copies a Git administrative folder: folders and regular files
// only, never following a link.
func copyTree(from, to string) error {
	return filepath.Walk(from, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		switch {
		case info.IsDir():
			return os.MkdirAll(target, 0o755)
		case info.Mode().IsRegular():
			return copyFile(path, target, info.Mode().Perm())
		default:
			return nil
		}
	})
}

func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func randomSuffix() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
