package power

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// RetiredExtension is an installed extension Lazybox removed because it no
// longer ships it.
type RetiredExtension struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Edited: the person had changed its files, so its folder was kept at
	// KeptAt instead of deleted.
	Edited    bool   `json:"edited"`
	KeptAt    string `json:"keptAt,omitempty"`
	RetiredAt int64  `json:"retiredAt"`
}

// RetiredExtensionsDir is the extensions folder's subfolder that keeps an
// edited extension Lazybox stopped shipping. It is hidden, so the scan never
// takes it for an extension.
const RetiredExtensionsDir = ".retired"

// lazyboxAuthor is the author every bundled example's manifest names.
const lazyboxAuthor = "Lazybox"

// shippedFiles is every version of every example Lazybox ever bundled, still
// shipped or retired, by the SHA-256 of each file
// (scripts/shipped-extensions.mjs writes it from the history of main and this
// checkout).
//
//go:embed shipped_extensions.json
var shippedFiles []byte

type shippedCatalog struct {
	Extensions map[string]shippedEntry `json:"extensions"`
}

type shippedEntry struct {
	// Files: every SHA-256 each file had in any version.
	Files map[string][]string `json:"files"`
	// StarterShared are sums the starter also wrote: they say nothing of
	// where a folder came from.
	StarterShared []string `json:"starterShared"`
	// Versions: each shipped version, oldest first, as the index of each of
	// its files' sum in Files.
	Versions []map[string]int `json:"versions"`
}

func parseShippedCatalog() (shippedCatalog, error) {
	var catalog shippedCatalog
	if err := json.Unmarshal(shippedFiles, &catalog); err != nil {
		return catalog, fmt.Errorf("shipped extensions catalog: %w", err)
	}
	return catalog, nil
}

func (e *Extensions) retiredPath() string {
	if e.approvalsPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(e.approvalsPath), "extensions-retired.json")
}

// RetireUnshipped uninstalls, through the same path as Remove, every
// installed extension that is a copy of an example Lazybox no longer ships.
// A copy whose files are all ones Lazybox shipped is deleted; an edited one
// is moved to .retired/<id>-<date> in the extensions folder. A folder that
// holds none of the shipped files and does not name Lazybox as its author
// (the person's own, under the same name) is never touched. Running it again does nothing: what it retired is gone.
func (e *Extensions) RetireUnshipped(now time.Time) ([]RetiredExtension, error) {
	catalog, err := parseShippedCatalog()
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.reloadLocked()
	shipping := map[string]bool{}
	for _, x := range ExtensionExamples() {
		shipping[x.ID] = true
	}
	var retired []RetiredExtension
	var problems []error
	for _, info := range slices.Clone(e.snap.Extensions) {
		entry, known := catalog.Extensions[info.ID]
		if !known || shipping[info.ID] {
			continue
		}
		bundled, edited, err := compareShipped(info.Path, entry.Files, entry.StarterShared)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", info.ID, err))
			continue
		}
		// A copy from before the repository's history (the 0.1.0 preview
		// squashed it) matches no file, but still names Lazybox as its author,
		// which the starter never writes. Being unknown bytes, it is kept.
		if !bundled && info.Manifest.Author != lazyboxAuthor {
			continue
		}
		r := RetiredExtension{ID: info.ID, Name: nameOf(info), Edited: edited, RetiredAt: now.UnixMilli()}
		if edited {
			r.KeptAt = keepPath(filepath.Join(e.dir, RetiredExtensionsDir), info.ID, now)
		}
		if _, err := e.removeLocked(info.ID, r.KeptAt); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", info.ID, err))
			continue
		}
		if edited {
			log.Printf("extensions: retired %s, which Lazybox no longer ships; it was edited, so its folder is kept at %s", info.ID, r.KeptAt)
		} else {
			log.Printf("extensions: retired %s, which Lazybox no longer ships", info.ID)
		}
		retired = append(retired, r)
	}
	if len(retired) > 0 {
		e.retired = append(e.retired, retired...)
		if path := e.retiredPath(); path != "" {
			data, _ := json.MarshalIndent(e.retired, "", "  ")
			if err := writeAtomic(path, data); err != nil {
				problems = append(problems, err)
			}
		}
		e.stamp = ""
		e.reloadLocked()
	}
	return retired, errors.Join(problems...)
}

// compareShipped says whether folder is a copy of a shipped example (one of
// its files, other than the starter's, is byte for byte one it shipped) and
// whether it was edited (any file is not one it shipped).
func compareShipped(folder string, files map[string][]string, starter []string) (bundled, edited bool, err error) {
	err = filepath.WalkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(folder, p)
		// Hidden files (.DS_Store) are not the extension's, as in the scan.
		if rel != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			edited = true
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		hexSum := hex.EncodeToString(sum[:])
		if !slices.Contains(files[filepath.ToSlash(rel)], hexSum) {
			edited = true
		} else if !slices.Contains(starter, hexSum) {
			bundled = true
		}
		return nil
	})
	return bundled, edited, err
}

// keepPath is a folder under dir for id that does not exist yet.
func keepPath(dir, id string, now time.Time) string {
	base := filepath.Join(dir, id+"-"+now.Format("2006-01-02"))
	path := base
	for n := 2; ; n++ {
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			return path
		}
		path = fmt.Sprintf("%s-%d", base, n)
	}
}
