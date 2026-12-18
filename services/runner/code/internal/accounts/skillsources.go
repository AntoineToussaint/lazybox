package accounts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"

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
//
// Several Runners (Dev, Working) share one store and keep their own
// settings. Each records the links it wants under its own name (Skills.Owner)
// and a link stays while any of them wants it: a Runner that chose nothing
// never removes what another chose.

// SkillSource is a directory of Agent Skills and the skills chosen from it.
type SkillSource struct {
	// Path is absolute: a checkout whose skills are under skills/, or a
	// directory of skills.
	Path string
	// Skills names the chosen skills, each a directory of the source.
	Skills []string
}

// Skills is one Runner's choice of skills from sources.
type Skills struct {
	// Owner names the Runner that chose: its state directory. Empty: this
	// Share links no source and leaves every Runner's links as they are.
	Owner   string
	Sources []SkillSource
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
// sources, by the Runner that wanted each: a link is removed only when it
// is one of them and no Runner wants it any more.
const skillSourceManifest = "skill-sources.json"

type skillManifest struct {
	// Owners: Runner → skill name → the source directory it links to.
	Owners map[string]map[string]string `json:"owners"`
}

// A source is someone else's checkout: what is read from it is bounded.
const (
	// maxSourceEntries bounds the directory entries of a source looked at.
	maxSourceEntries = 2048
	// maxSkillFrontMatter bounds what is read of one SKILL.md: the front
	// matter that describes the skill is at its top.
	maxSkillFrontMatter = 64 << 10
)

// SkillsIn lists the skills of the source at path, by name: the directories
// holding a SKILL.md under path/skills, or under path itself when it has no
// such directory. Names starting with a dot and "synced" (the account's own
// skills in Claude Code) are never skills of a source. A SKILL.md that is
// not a regular file is no skill, and only its first maxSkillFrontMatter
// bytes are read. A source that cannot be read in full is an error, never a
// shorter list: the choices made in it are kept.
func SkillsIn(path string) ([]SourceSkill, error) {
	if !filepath.IsAbs(path) {
		return nil, errors.New("the path must be absolute")
	}
	path = filepath.Clean(path)
	if info, err := os.Stat(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errors.New("no such directory")
		}
		return nil, readProblem(err)
	} else if !info.IsDir() {
		return nil, errors.New("not a directory")
	}
	for _, root := range []string{filepath.Join(path, "skills"), path} {
		if info, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
			continue
		} else if err != nil {
			return nil, readProblem(err)
		}
		out, err := skillsUnder(root)
		if err != nil {
			return nil, err
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, nil
}

// readProblem says why a source could not be read, without its path: the
// caller names the source.
func readProblem(err error) error {
	var at *fs.PathError
	if errors.As(err, &at) {
		return errors.New(at.Err.Error())
	}
	return err
}

func skillsUnder(root string) ([]SourceSkill, error) {
	dir, err := os.Open(root)
	if err != nil {
		return nil, readProblem(err)
	}
	defer dir.Close()
	list, err := dir.ReadDir(maxSourceEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, readProblem(err)
	}
	if len(list) > maxSourceEntries {
		return nil, errors.New("more than 2048 entries: give the directory that holds the skills")
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name() < list[j].Name() })
	var out []SourceSkill
	for _, e := range list {
		name := e.Name()
		if strings.HasPrefix(name, ".") || name == "synced" {
			continue
		}
		at := filepath.Join(root, name)
		file := filepath.Join(at, "SKILL.md")
		// Followed, as agents follow it: a link to a device or a pipe is
		// not opened.
		info, err := os.Stat(file)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue
		}
		if err != nil {
			return nil, readProblem(err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(file)
		if err != nil {
			return nil, readProblem(err)
		}
		data, err := io.ReadAll(io.LimitReader(f, maxSkillFrontMatter))
		f.Close()
		if err != nil {
			return nil, readProblem(err)
		}
		out = append(out, SourceSkill{Name: name, Description: skillDescription(data), Dir: at})
	}
	return out, nil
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

// skillSourceLayer links the skills chosen makes into the store, and removes
// the links no Runner wants any more. personal is the person's own
// configuration: a skill they keep there, for either provider, is theirs
// under that name whichever agent starts first, and so is one this
// subscription wrote itself. A source that cannot be read links nothing,
// and is linked again once it can.
//
// A link whose removal fails stays recorded, so the next start removes it.
func (s sharer) skillSourceLayer(chosen Skills, personal Personal) error {
	if chosen.Owner == "" {
		return nil
	}
	wanted := map[string]string{}
	for _, source := range chosen.Sources {
		offered, err := SkillsIn(source.Path)
		if err != nil {
			s.report.Skipped = append(s.report.Skipped, source.Path+" ("+err.Error()+")")
			continue
		}
		for _, skill := range offered {
			if !slices.Contains(source.Skills, skill.Name) {
				continue
			}
			if personal.HasSkill(skill.Name) {
				s.report.Skipped = append(s.report.Skipped, skill.Dir+" (your own skill of that name is kept)")
				continue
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
	file := filepath.Join(s.store, skillSourceManifest)
	before, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var manifest skillManifest
	if len(before) > 0 && json.Unmarshal(before, &manifest) != nil {
		manifest = skillManifest{}
	}
	if manifest.Owners == nil {
		manifest.Owners = map[string]map[string]string{}
	}
	// What each Runner wants now: this one as chosen, another as it
	// recorded, and one whose state is gone nothing.
	wants := map[string]map[string]string{chosen.Owner: wanted}
	for owner, links := range manifest.Owners {
		if owner == chosen.Owner {
			continue
		}
		if _, err := os.Stat(owner); errors.Is(err, fs.ErrNotExist) {
			wants[owner] = map[string]string{}
			continue
		}
		// The person's own skill takes its name back whichever Runner
		// starts an agent next, not only the one that chose the source's.
		kept := map[string]string{}
		for name, target := range links {
			if !personal.HasSkill(name) {
				kept[name] = target
			}
		}
		wants[owner] = kept
	}
	stillWanted := func(name, target string) bool {
		for _, links := range wants {
			if links[name] == target {
				return true
			}
		}
		return false
	}
	var errs []error
	next := map[string]map[string]string{}
	record := func(owner, name, target string) {
		if next[owner] == nil {
			next[owner] = map[string]string{}
		}
		next[owner][name] = target
	}
	for owner, links := range manifest.Owners {
		for name, target := range links {
			if wants[owner][name] == target {
				if owner != chosen.Owner {
					record(owner, name, target)
				}
				continue
			}
			if stillWanted(name, target) {
				continue
			}
			at := filepath.Join(s.store, "skills", name)
			got, err := os.Readlink(at)
			switch {
			case err == nil && got == target:
				if err = os.Remove(at); err != nil && !errors.Is(err, fs.ErrNotExist) {
					errs = append(errs, err)
					record(owner, name, target)
				}
			case err == nil, errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.EINVAL):
				// Replaced by another entry, or gone: no longer this layer's.
			default:
				errs = append(errs, err)
				record(owner, name, target)
			}
		}
	}
	// A link already there is this layer's only when the manifest says a
	// Runner made it: a link the person made to the same directory is theirs,
	// and is never recorded, so it is never removed.
	recorded := func(name, target string) bool {
		for _, links := range manifest.Owners {
			if links[name] == target {
				return true
			}
		}
		return false
	}
	names := make([]string, 0, len(wanted))
	for name := range wanted {
		names = append(names, name)
	}
	sort.Strings(names)
	var create []string
	for _, name := range names {
		at, target := filepath.Join(s.store, "skills", name), wanted[name]
		got, err := os.Readlink(at)
		switch {
		case err == nil && got == target && recorded(name, target):
			record(chosen.Owner, name, target)
		case err == nil && got == target:
			s.report.Skipped = append(s.report.Skipped, target+" (your own link to it is kept)")
		case err == nil, errors.Is(err, syscall.EINVAL):
			// A subscription's own skill or a different source won the name.
			s.report.Skipped = append(s.report.Skipped, target+" (the subscriptions' skill of that name is kept)")
		case !errors.Is(err, fs.ErrNotExist):
			// A failed inspection cannot establish that we lost ownership.
			// The next start may need to withdraw this very link.
			if manifest.Owners[chosen.Owner][name] == target {
				record(chosen.Owner, name, target)
			}
			errs = append(errs, err)
		default:
			// Recorded before it is made: a link is never there without the
			// record that lets a later start withdraw it.
			record(chosen.Owner, name, target)
			create = append(create, name)
		}
	}
	after, err := json.MarshalIndent(skillManifest{Owners: next}, "", "  ")
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	after = append(after, '\n')
	switch {
	case len(next) == 0 && len(before) == 0:
	case len(next) == 0:
		err = os.Remove(file)
	case !bytes.Equal(before, after):
		if err = os.MkdirAll(s.store, 0700); err == nil {
			err = writeAtomic(file, after)
		}
	}
	if err != nil {
		// Without the record, no new link: the skills linked before stay.
		return errors.Join(append(errs, fmt.Errorf("recording the links: %w", err))...)
	}
	for _, name := range create {
		at := filepath.Join(s.store, "skills", name)
		if err := os.MkdirAll(filepath.Dir(at), 0700); err != nil {
			errs = append(errs, err)
			continue
		}
		// One that cannot be made stays recorded: the next start makes it,
		// or drops the record when the skill is no longer chosen.
		if err := os.Symlink(wanted[name], at); err != nil {
			errs = append(errs, err)
			continue
		}
		s.report.Sources++
	}
	return errors.Join(errs...)
}

// HasSkill: the person keeps a skill of that name in their own
// configuration, for either provider.
func (p Personal) HasSkill(name string) bool {
	for _, own := range []string{p.Claude, p.Codex} {
		if own == "" {
			continue
		}
		if _, err := os.Lstat(filepath.Join(own, "skills", name)); err == nil {
			return true
		}
	}
	return false
}
