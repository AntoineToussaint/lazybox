package repositories

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

// Relocate rewrites the ownership record of every source copy under root
// after root moved (ENVIRONMENTS.md, "Move the environments"). The record
// names the copy's own path, and the importer owns only a copy whose record
// agrees with where it is (owns): one that still names the old path is never
// refreshed again. move maps a path from before the move to where it is now.
// It answers how many records it rewrote, and may be run again.
func Relocate(root string, move func(string) string) (int, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		marker := filepath.Join(root, entry.Name(), "source.git", "lazybox-source.json")
		info, err := os.Lstat(marker)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return changed, err
		}
		// What owns accepts as a record; anything else is not one of ours.
		if !info.Mode().IsRegular() || info.Size() > 8192 {
			continue
		}
		data, err := os.ReadFile(marker)
		if err != nil {
			return changed, err
		}
		var saved collections.Repository
		if json.Unmarshal(data, &saved) != nil {
			continue
		}
		path, home := move(saved.Path), move(saved.Home)
		if path == saved.Path && home == saved.Home {
			continue
		}
		saved.Path, saved.Home = path, home
		if data, err = json.Marshal(saved); err != nil {
			return changed, err
		}
		if err = atomicfile.WriteFile(marker, data); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}
