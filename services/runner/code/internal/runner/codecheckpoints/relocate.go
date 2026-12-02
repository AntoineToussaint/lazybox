package codecheckpoints

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Relocate rewrites the worktree paths in the checkpoint records under root
// after the worktrees moved (ENVIRONMENTS.md, "Move the environments"). A
// checkpoint names each repository's worktree by absolute path, and a diff, a
// revert or an undo runs Git there: with the old path, every checkpoint taken
// before the move could no longer be restored. move maps a path from before
// the move to where it is now. It answers how many records it rewrote, and
// may be run again.
func Relocate(root string, move func(string) string) (int, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	m := &Manager{root: root}
	changed := 0
	for _, entry := range entries {
		id, isRecord := strings.CutSuffix(entry.Name(), ".json")
		if entry.IsDir() || !isRecord || strings.HasPrefix(id, ".") {
			continue
		}
		r, err := m.load(id)
		if err != nil {
			return changed, errors.Join(errors.New("checkpoint record "+filepath.Join(root, entry.Name())), err)
		}
		// save names the file after the conversation; a record filed under
		// another name is not one this store wrote.
		if r.Conversation != id {
			continue
		}
		moved := false
		point := func(p *Point) {
			if p == nil {
				return
			}
			for i := range p.Repos {
				if now := move(p.Repos[i].Path); now != p.Repos[i].Path {
					p.Repos[i].Path, moved = now, true
				}
			}
		}
		for i := range r.Turns {
			point(&r.Turns[i].Before)
			point(r.Turns[i].After)
		}
		for i := range r.Reverts {
			point(&r.Reverts[i].Safety)
			point(&r.Reverts[i].Target)
		}
		for member, last := range r.Last {
			if now := move(last.Path); now != last.Path {
				last.Path, moved = now, true
				r.Last[member] = last
			}
		}
		if !moved {
			continue
		}
		if err = m.save(r); err != nil {
			return changed, err
		}
		changed++
	}
	return changed, nil
}
