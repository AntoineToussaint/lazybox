package power

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// Bundled examples Lazybox updates (EXTENSIONS.md, "When Lazybox updates a
// bundled extension"). An installed copy of an example Lazybox still ships is
// compared, at Runner start, with every version Lazybox shipped of it
// (shipped_extensions.json):
//
//   - the version Lazybox ships now: left alone;
//   - exactly an older version (unedited): its files are replaced with the
//     current ones, staged beside it and swapped in, and its approval is kept,
//     so what the new version asks for beyond it needs the person's approval;
//   - no version (the person edited it): never touched, only marked, and the
//     person may replace it, their copy moved to .retired/<id>-<date> first.

// UpdatedExtension is an installed copy of a bundled example Lazybox replaced
// with the version it ships now.
type UpdatedExtension struct {
	ID         string `json:"id"`
	OldName    string `json:"oldName"`
	OldVersion string `json:"oldVersion"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	// NeedsApproval: the new version asks for grants or hosts the person had
	// not approved. It runs with what was approved until they review it.
	NeedsApproval bool  `json:"needsApproval,omitempty"`
	UpdatedAt     int64 `json:"updatedAt"`
}

// ShippedUpdate marks an installed copy of a bundled example the person
// edited: Lazybox ships another version, which it offers and never applies.
type ShippedUpdate struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// refreshLockName is the extensions folder's lock: Dev and Working may share
// the folder, and only one of them changes a copy at a time.
const refreshLockName = ".lazybox-refresh.lock"

// Hidden siblings of an extension's folder while it is swapped: the new files
// being written, and the old copy until it is deleted.
const (
	stagingPrefix  = ".staging-"
	replacedPrefix = ".replaced-"
)

var bundled = sync.OnceValues(func() (map[string]ExtensionManifest, map[string]map[string]string) {
	manifests, files := map[string]ExtensionManifest{}, map[string]map[string]string{}
	entries, _ := extensionAssets.ReadDir("extensions/examples")
	for _, entry := range entries {
		root := "extensions/examples/" + entry.Name()
		data, err := extensionAssets.ReadFile(root + "/" + ExtensionManifestName)
		if err != nil {
			continue
		}
		manifests[entry.Name()], _, _ = ParseExtension(data)
		sums := map[string]string{}
		_ = fs.WalkDir(extensionAssets, root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := extensionAssets.ReadFile(p)
			if err != nil {
				return err
			}
			sums[strings.TrimPrefix(p, root+"/")] = sha256Hex(data)
			return nil
		})
		files[entry.Name()] = sums
	}
	return manifests, files
})

var shippedCatalogOnce = sync.OnceValues(parseShippedCatalog)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// version is one shipped version: path → SHA-256.
func (s shippedEntry) version(i int) map[string]string {
	out := map[string]string{}
	for path, n := range s.Versions[i] {
		if sums := s.Files[path]; n >= 0 && n < len(sums) {
			out[path] = sums[n]
		}
	}
	return out
}

// shippedVersion says whether files are exactly one version Lazybox shipped.
func (s shippedEntry) shippedVersion(files map[string]string) bool {
	for i := range s.Versions {
		if maps.Equal(s.version(i), files) {
			return true
		}
	}
	return false
}

// folderSums is every file of an installed folder the scan reads (hidden ones
// are not the extension's), by SHA-256. ok is false when it holds anything
// but regular files, which no shipped version did.
func folderSums(folder string) (sums map[string]string, ok bool, err error) {
	sums, ok, _, err = folderContents(folder)
	return sums, ok, err
}

// folderContents is folderSums, and whether the folder also holds a hidden
// entry the person may have put there (a .git, notes, an .env; .DS_Store
// aside). Replacing such a folder would delete it, so a refresh leaves it be.
func folderContents(folder string) (sums map[string]string, ok, hidden bool, err error) {
	sums, ok = map[string]string{}, true
	err = filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(folder, p)
		if rel != "." && strings.HasPrefix(d.Name(), ".") {
			if d.Name() != ".DS_Store" {
				hidden = true
			}
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			ok = false
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sums[filepath.ToSlash(rel)] = sha256Hex(data)
		return nil
	})
	return sums, ok, hidden, err
}

// shippedUpdate says whether the folder is an edited copy of the bundled
// example id: it is one of Lazybox's (a file Lazybox shipped of it, other
// than what the starter also writes, or its manifest names Lazybox), and is
// not exactly any version Lazybox shipped. A person's own extension under an
// example's name is not.
func shippedUpdate(id, folder, author string) *ShippedUpdate {
	manifests, current := bundled()
	m, shipping := manifests[id]
	catalog, err := shippedCatalogOnce()
	if !shipping || err != nil {
		return nil
	}
	sums, regular, hidden, err := folderContents(folder)
	if err != nil || (regular && maps.Equal(sums, current[id])) {
		return nil
	}
	entry := catalog.Extensions[id]
	if regular && !hidden && entry.shippedVersion(sums) {
		return nil // an older version, unedited: the next start refreshes it
	}
	if author != lazyboxAuthor {
		ours, _, err := compareShipped(folder, entry.Files, entry.StarterShared)
		if err != nil || !ours {
			return nil
		}
	}
	return &ShippedUpdate{Name: m.Name, Version: m.Version}
}

// Test seams: testHookLockWait runs when the folder's lock is held by another
// and lockFolder starts waiting for it; testHookBeforeSwap runs once a copy
// is found out of date, before its files are swapped.
var (
	testHookLockWait   func()
	testHookBeforeSwap func(id string)
)

type editedMark struct {
	digest string
	update *ShippedUpdate
}

// shippedUpdateOf is shippedUpdate, read again only when the folder's digest
// changed since. Called under e.mu.
func (e *Extensions) shippedUpdateOf(id, folder, digest, author string) *ShippedUpdate {
	manifests, _ := bundled()
	if _, shipping := manifests[id]; !shipping {
		return nil
	}
	if m, ok := e.edited[id]; ok && m.digest == digest {
		return m.update
	}
	u := shippedUpdate(id, folder, author)
	if e.edited == nil {
		e.edited = map[string]editedMark{}
	}
	e.edited[id] = editedMark{digest: digest, update: u}
	return u
}

// lockFolder holds the extensions folder's lock until the returned func runs.
// Another Runner sharing the folder waits for it: the lock is held only while
// copies are compared and swapped.
func lockFolder(dir string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, refreshLockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		if testHookLockWait != nil {
			testHookLockWait()
		}
		for err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX); errors.Is(err, syscall.EINTR); {
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		}
	}
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("lock %s: %w", f.Name(), err)
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

func (e *Extensions) updatedPath() string {
	if e.approvalsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(e.approvalsPath), "extensions-updated.json")
}

// RefreshShipped replaces every installed copy of an older version of an
// example Lazybox still ships, unedited, with the version it ships now (see
// the top of this file). It keeps each one's approval, closes its open
// panels, records what it updated (extensions-updated.json) and returns it.
// A copy already current, an edited one, and anything else is left alone, so
// running it again does nothing. Another Runner sharing the folder waits for
// the first, and then finds every copy current.
func (e *Extensions) RefreshShipped(now time.Time) ([]UpdatedExtension, error) {
	catalog, err := shippedCatalogOnce()
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(e.dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	unlock, err := lockFolder(e.dir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	problems := []error{recoverSwaps(e.dir)}
	e.reloadLocked()
	manifests, current := bundled()
	var updated []UpdatedExtension
	for _, info := range slices.Clone(e.snap.Extensions) {
		next, shipping := manifests[info.ID]
		if !shipping {
			continue
		}
		sums, regular, hidden, err := folderContents(info.Path)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", info.ID, err))
			continue
		}
		if !regular || hidden || maps.Equal(sums, current[info.ID]) || !catalog.Extensions[info.ID].shippedVersion(sums) {
			continue
		}
		if testHookBeforeSwap != nil {
			testHookBeforeSwap(info.ID)
		}
		if err := e.swapShippedLocked(info.ID, ""); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", info.ID, err))
			continue
		}
		u := UpdatedExtension{ID: info.ID, OldName: nameOf(info), OldVersion: info.Manifest.Version, Name: next.Name, Version: next.Version, UpdatedAt: now.UnixMilli()}
		if a, ok := e.approvals[info.ID]; ok {
			u.NeedsApproval = !subset(next.Grants, a.Grants) || !subset(next.Hosts, a.Hosts)
		}
		log.Printf("extensions: updated %s %s to the %s %s Lazybox ships now", u.OldName, u.OldVersion, u.Name, u.Version)
		updated = append(updated, u)
	}
	if len(updated) > 0 {
		e.updated = append(e.updated, updated...)
		if path := e.updatedPath(); path != "" {
			data, _ := json.MarshalIndent(e.updated, "", "  ")
			if err := writeAtomic(path, data); err != nil {
				problems = append(problems, err)
			}
		}
	}
	e.stamp = ""
	e.reloadLocked()
	return updated, errors.Join(problems...)
}

// ReplaceWithShipped replaces an installed copy of a bundled example (one the
// person edited, typically) with the version Lazybox ships now. Their copy is
// moved to .retired/<id>-<date> in the extensions folder first, never
// deleted; the approval is kept, as for an update. A copy already current is
// left as it is.
func (e *Extensions) ReplaceWithShipped(id string, now time.Time) (ExtensionsSnapshot, error) {
	manifests, _ := bundled()
	if _, shipping := manifests[id]; !shipping {
		return e.Snapshot(), refuse("Lazybox does not ship an extension %q", id)
	}
	if _, err := os.Stat(filepath.Join(e.dir, id)); err != nil {
		return e.Snapshot(), ErrNoExtension
	}
	unlock, err := lockFolder(e.dir)
	if err != nil {
		return e.Snapshot(), err
	}
	defer unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reloadLocked()
	info, ok := e.snap.Find(id)
	if !ok {
		return e.snap, ErrNoExtension
	}
	_, current := bundled()
	if sums, regular, err := folderSums(info.Path); err == nil && regular && maps.Equal(sums, current[id]) {
		return e.snap, nil
	}
	keep := keepPath(filepath.Join(e.dir, RetiredExtensionsDir), id, now)
	if err := e.swapShippedLocked(id, keep); err != nil {
		return e.snap, err
	}
	log.Printf("extensions: replaced %s with the version Lazybox ships; the previous copy is kept at %s", id, keep)
	e.stamp = ""
	snap, _ := e.reloadLocked()
	return snap, nil
}

// swapShippedLocked writes the bundled example id beside its installed
// folder, swaps it in, and then deletes the old copy, or moves it to keepAt
// when that is set. The extension's open panels close: they reopen on the
// new files with what is approved.
func (e *Extensions) swapShippedLocked(id, keepAt string) error {
	folder := filepath.Join(e.dir, id)
	token := randomToken(9)
	stage := filepath.Join(e.dir, stagingPrefix+id+"."+token)
	if err := os.Mkdir(stage, 0o700); err != nil {
		return err
	}
	root := "extensions/examples/" + id
	err := fs.WalkDir(extensionAssets, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := extensionAssets.ReadFile(p)
		if err != nil {
			return err
		}
		out := filepath.Join(stage, filepath.FromSlash(strings.TrimPrefix(p, root+"/")))
		if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o600)
	})
	if err != nil {
		_ = os.RemoveAll(stage)
		return err
	}
	old := keepAt
	if old == "" {
		old = filepath.Join(e.dir, replacedPrefix+id+"."+token)
	} else if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		_ = os.RemoveAll(stage)
		return err
	}
	if err := os.Rename(folder, old); err != nil {
		_ = os.RemoveAll(stage)
		return err
	}
	if err := os.Rename(stage, folder); err != nil {
		_ = os.Rename(old, folder)
		_ = os.RemoveAll(stage)
		return err
	}
	for _, s := range e.sessions {
		if s.Extension == id {
			e.dropLocked(s)
		}
	}
	if keepAt == "" {
		return os.RemoveAll(old)
	}
	return nil
}

// recoverSwaps finishes what a Runner stopped in the middle of a swap left:
// a staged copy goes; an old copy goes once the new one is in place, and is
// put back when it is not.
func recoverSwaps(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var problems []error
	for _, entry := range entries {
		name := entry.Name()
		path := filepath.Join(dir, name)
		switch {
		case strings.HasPrefix(name, stagingPrefix):
			problems = append(problems, os.RemoveAll(path))
		case strings.HasPrefix(name, replacedPrefix):
			id, _, _ := strings.Cut(strings.TrimPrefix(name, replacedPrefix), ".")
			if _, err := os.Lstat(filepath.Join(dir, id)); errors.Is(err, fs.ErrNotExist) && ExtensionIDPattern.MatchString(id) {
				problems = append(problems, os.Rename(path, filepath.Join(dir, id)))
			} else {
				problems = append(problems, os.RemoveAll(path))
			}
		}
	}
	return errors.Join(problems...)
}

// ShippedFileDiff is one file in which an installed copy and the version
// Lazybox ships differ.
type ShippedFileDiff struct {
	Path string
	// Change: "changed", "added" (only in the shipped version) or "removed"
	// (only in the installed copy).
	Change             string
	Installed, Shipped string
	// Binary: not text, or too large to show; only that it differs is said.
	Binary bool
}

// maxDiffText is the largest file a difference shows as text.
const maxDiffText = 256 << 10

// ShippedDiff is how an installed copy of a bundled example differs from the
// version Lazybox ships now, file by file, and that version's manifest.
func (e *Extensions) ShippedDiff(id string) (ExtensionManifest, []ShippedFileDiff, error) {
	manifests, current := bundled()
	next, shipping := manifests[id]
	if !shipping {
		return next, nil, refuse("Lazybox does not ship an extension %q", id)
	}
	folder := filepath.Join(e.dir, id)
	if !ExtensionIDPattern.MatchString(id) {
		return next, nil, ErrNoExtension
	}
	sums, _, err := folderSums(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return next, nil, ErrNoExtension
	} else if err != nil {
		return next, nil, err
	}
	read := func(data []byte, err error) (string, bool) {
		if err != nil || len(data) > maxDiffText || !utf8.Valid(data) {
			return "", true
		}
		return string(data), false
	}
	var out []ShippedFileDiff
	paths := slices.Collect(maps.Keys(sums))
	for p := range current[id] {
		if _, ok := sums[p]; !ok {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	for _, path := range paths {
		mine, has := sums[path]
		theirs, ships := current[id][path]
		if has && ships && mine == theirs {
			continue
		}
		d := ShippedFileDiff{Path: path, Change: "changed"}
		var binary bool
		if has {
			d.Installed, binary = read(os.ReadFile(filepath.Join(folder, filepath.FromSlash(path))))
			d.Binary = d.Binary || binary
		} else {
			d.Change = "added"
		}
		if ships {
			d.Shipped, binary = read(extensionAssets.ReadFile("extensions/examples/" + id + "/" + path))
			d.Binary = d.Binary || binary
		} else {
			d.Change = "removed"
		}
		if d.Binary {
			d.Installed, d.Shipped = "", ""
		}
		out = append(out, d)
	}
	return next, out, nil
}
