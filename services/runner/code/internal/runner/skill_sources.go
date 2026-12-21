package runner

import (
	"fmt"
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
			if personal.HasSkill(skill.Name) {
				view.Own = append(view.Own, skill.Name)
			}
		}
		out = append(out, view)
	}
	return out
}

// PersonalSkills are the skills of the person's own configuration, for either
// provider, each name once (Claude Code's first). A directory that cannot be
// read has none.
func (b *Bench) PersonalSkills() []accounts.SourceSkill {
	personal := accounts.PersonalDirs(b.Config.MCPEnvironment)
	var out []accounts.SourceSkill
	seen := map[string]bool{}
	for _, own := range []string{personal.Claude, personal.Codex} {
		if own == "" {
			continue
		}
		skills, _ := accounts.SkillsIn(filepath.Join(own, "skills"))
		for _, skill := range skills {
			if !seen[skill.Name] {
				seen[skill.Name] = true
				out = append(out, skill)
			}
		}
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

// skillSources is this Runner's choice as accounts.ShareWith links it. The
// store is shared by the Runners of one subscription state (Dev, Working),
// each with its own settings: the choice is recorded under this Runner's
// state directory, and a link stays while any of them wants it. A Bench
// without settings or state chooses nothing and removes nothing.
func (b *Bench) skillSources() accounts.Skills {
	if b.Preferences == nil || !filepath.IsAbs(b.Config.State) {
		return accounts.Skills{}
	}
	chosen := accounts.Skills{Owner: filepath.Clean(b.Config.State)}
	for _, source := range b.Preferences.Snapshot().SkillSources {
		chosen.Sources = append(chosen.Sources, accounts.SkillSource{Path: source.Path, Skills: source.Skills})
	}
	return chosen
}
