package runner

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
)

// SkillSourceView is a skill source as Settings → Skills shows it: what the
// person chose, and what the source offers now.
type SkillSourceView struct {
	preferences.SkillSource
	Available []accounts.SourceSkill
	// Own names the offered skills the person's own configuration already
	// has under that name: theirs is the one agents get.
	Own []string
	// Problem is why the source cannot be read; its skills reach no agent
	// until it can be.
	Problem string
}

// SkillSources reads each saved skill source (SKILLS.md).
func (b *Bench) SkillSources() []SkillSourceView {
	personal := accounts.PersonalDirs(b.Config.MCPEnvironment)
	var out []SkillSourceView
	for _, source := range b.Preferences.Snapshot().SkillSources {
		view := SkillSourceView{SkillSource: source}
		offered, err := accounts.SkillsIn(source.Path)
		switch {
		case err != nil:
			view.Problem = err.Error()
		case len(offered) == 0:
			view.Problem = "no skills found: a skill is a directory holding a SKILL.md, in the source or in its skills directory"
		}
		view.Available = offered
		for _, skill := range offered {
			for _, own := range []string{personal.Claude, personal.Codex} {
				if own == "" {
					continue
				}
				if _, err := os.Stat(filepath.Join(own, "skills", skill.Name)); err == nil {
					view.Own = append(view.Own, skill.Name)
					break
				}
			}
		}
		out = append(out, view)
	}
	return out
}

// ResolveSkillSources is what a save of sources stores: each path made
// absolute (~/ is the person's home directory), a source added by this save
// refused unless it is a directory with skills, and each choice kept only
// while its source offers it. A source saved before that cannot be read now
// keeps its choices: it is linked again once it can be.
func (b *Bench) ResolveSkillSources(sources []preferences.SkillSource) ([]preferences.SkillSource, error) {
	saved := map[string]bool{}
	for _, source := range b.Preferences.Snapshot().SkillSources {
		saved[source.Path] = true
	}
	var out []preferences.SkillSource
	for _, source := range sources {
		path := strings.TrimSpace(source.Path)
		if rest, home := strings.CutPrefix(path, "~/"); home && b.Config.MCPEnvironment != nil && b.Config.MCPEnvironment("HOME") != "" {
			path = filepath.Join(b.Config.MCPEnvironment("HOME"), rest)
		}
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("%s: give the full path of the directory", source.Path)
		}
		path = filepath.Clean(path)
		offered, err := accounts.SkillsIn(path)
		if !saved[path] {
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if len(offered) == 0 {
				return nil, fmt.Errorf("%s: no skills found: a skill is a directory holding a SKILL.md, in the source or in its skills directory", path)
			}
		}
		next := preferences.SkillSource{Path: path}
		for _, name := range source.Skills {
			known := err != nil || slices.ContainsFunc(offered, func(s accounts.SourceSkill) bool { return s.Name == name })
			if known && !slices.Contains(next.Skills, name) {
				next.Skills = append(next.Skills, name)
			}
		}
		out = append(out, next)
	}
	return out, nil
}

// skillSources are the saved sources as accounts.Share links them; a Bench
// without settings has none.
func (b *Bench) skillSources() []accounts.SkillSource {
	if b.Preferences == nil {
		return nil
	}
	var out []accounts.SkillSource
	for _, source := range b.Preferences.Snapshot().SkillSources {
		out = append(out, accounts.SkillSource{Path: source.Path, Skills: source.Skills})
	}
	return out
}
