package accounts

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Skill sources: skills the person takes from a directory someone else
// maintains (SKILLS.md).
//
// A team keeps its Agent Skills in a repository; the person chooses which of
// them every agent gets. Share links each chosen skill from the source into
// the store, so every subscription of Claude and Codex reads it, and an
// update of the source's checkout reaches them without another step. The
// source is read, never written, and nothing is linked into the person's own
// configuration.
//
// A skill of the person's own, or one a subscription wrote, keeps its name:
// the source's skill of that name is not linked.

// SkillSource is a directory of Agent Skills and the skills chosen from it.
type SkillSource struct {
	// Path is absolute: a checkout whose skills are under skills/, or a
	// directory of skills.
	Path string
	// Skills names the chosen skills, each a directory of the source.
	Skills []string
}

// SourceSkill is a skill a source offers.
type SourceSkill struct {
	// Name is its directory's, which is what agents call it.
	Name string
	// Description is SKILL.md's own, on one line; empty when it gives none.
	Description string
	// Dir is the skill's directory.
	Dir string
}

// skillSourceManifest records, in the store, the links Share made to skill
// sources: a link is removed only when it is one of them.
const skillSourceManifest = "skill-sources.json"

// SkillsIn lists the skills of the source at path, by name: the directories
// holding a SKILL.md under path/skills, or under path itself when it has no
// such directory. Names starting with a dot and "synced" (the account's own
// skills in Claude Code) are never skills of a source.
func SkillsIn(path string) ([]SourceSkill, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("the path must be absolute")
	}
	path = filepath.Clean(path)
	if info, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New("no such directory")
		}
		return nil, err
	} else if !info.IsDir() {
		return nil, errors.New("not a directory")
	}
	for _, root := range []string{filepath.Join(path, "skills"), path} {
		list, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		var out []SourceSkill
		for _, e := range list {
			name := e.Name()
			if strings.HasPrefix(name, ".") || name == "synced" {
				continue
			}
			dir := filepath.Join(root, name)
			data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
			if err != nil {
				continue
			}
			out = append(out, SourceSkill{Name: name, Description: skillDescription(data), Dir: dir})
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, nil
}

// skillDescription is the description of a SKILL.md's front matter, on one
// line.
func skillDescription(data []byte) string {
	rest, found := bytes.CutPrefix(data, []byte("---"))
	if !found {
		return ""
	}
	front, _, found := bytes.Cut(rest, []byte("\n---"))
	if !found {
		return ""
	}
	var meta struct {
		Description string `yaml:"description"`
	}
	if yaml.Unmarshal(front, &meta) != nil {
		return ""
	}
	return strings.Join(strings.Fields(meta.Description), " ")
}

// skillSourceLayer links the chosen skills of sources into the store, and
// removes the links it made to skills no longer chosen or offered. own is
// the person's own configuration: a skill they keep there is theirs under
// that name, and so is one this subscription wrote itself. A source that cannot be read links nothing, and is linked again
// once it can.
func (s sharer) skillSourceLayer(sources []SkillSource, own string) error {
	wanted := map[string]string{}
	for _, source := range sources {
		offered, err := SkillsIn(source.Path)
		if err != nil {
			s.report.Skipped = append(s.report.Skipped, source.Path+" ("+err.Error()+")")
			continue
		}
		for _, skill := range offered {
			if !slices.Contains(source.Skills, skill.Name) {
				continue
			}
			if own != "" {
				if _, err := os.Stat(filepath.Join(own, "skills", skill.Name)); err == nil {
					s.report.Skipped = append(s.report.Skipped, skill.Dir+" (your own skill of that name is kept)")
					continue
				}
			}
			// A skill this subscription wrote itself becomes the shared one.
			if info, err := os.Lstat(filepath.Join(s.home, "skills", skill.Name)); err == nil && info.Mode()&fs.ModeSymlink == 0 {
				s.report.Skipped = append(s.report.Skipped, skill.Dir+" (the subscriptions' skill of that name is kept)")
				continue
			}
			if _, taken := wanted[skill.Name]; !taken {
				wanted[skill.Name] = skill.Dir
			}
		}
	}
	manifest := filepath.Join(s.store, skillSourceManifest)
	linked := map[string]string{}
	before, err := os.ReadFile(manifest)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(before) > 0 && json.Unmarshal(before, &linked) != nil {
		linked = map[string]string{}
	}
	var errs []error
	for name, target := range linked {
		if wanted[name] == target {
			continue
		}
		at := filepath.Join(s.store, "skills", name)
		if got, err := os.Readlink(at); err == nil && got == target {
			errs = append(errs, os.Remove(at))
		}
		delete(linked, name)
	}
	names := make([]string, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		at, target := filepath.Join(s.store, "skills", name), wanted[name]
		if got, err := os.Readlink(at); err == nil && got == target {
			linked[name] = target
			continue
		}
		if _, err := os.Lstat(at); err == nil {
			// A subscription's own skill of that name is the shared one.
			s.report.Skipped = append(s.report.Skipped, target+" (the subscriptions' skill of that name is kept)")
			delete(linked, name)
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(at), 0700); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := os.Symlink(target, at); err != nil {
			errs = append(errs, err)
			continue
		}
		linked[name] = target
		s.report.Sources++
	}
	after, err := json.MarshalIndent(linked, "", "  ")
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	after = append(after, '\n')
	switch {
	case len(linked) == 0 && len(before) == 0:
	case len(linked) == 0:
		errs = append(errs, os.Remove(manifest))
	case !bytes.Equal(before, after):
		errs = append(errs, writeAtomic(manifest, after))
	}
	return errors.Join(errs...)
}
