package accounts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// source writes a team's checkout: skills under skills/, one directory that
// is no skill, and Claude's reserved name.
func source(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "team-skills")
	now := time.Now()
	put(t, filepath.Join(dir, "skills", "cr", "SKILL.md"), "---\nname: cr\ndescription: >\n  Prepare and publish\n  a pull request\n---\n\nSteps.\n", now)
	put(t, filepath.Join(dir, "skills", "plan", "SKILL.md"), "---\ndescription: \"Build a spec\"\n---\n", now)
	put(t, filepath.Join(dir, "skills", "status", "SKILL.md"), "no front matter", now)
	put(t, filepath.Join(dir, "skills", "stable", "workflow", "cr.md"), "an old catalog", now)
	put(t, filepath.Join(dir, "skills", "synced", "SKILL.md"), "reserved", now)
	put(t, filepath.Join(dir, "skills", ".hidden", "SKILL.md"), "hidden", now)
	return dir
}

func absent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("%s is still there (%v)", path, err)
	}
}

// A source offers the directories that hold a SKILL.md, with the
// description their front matter gives.
func TestASourceOffersItsSkillDirectories(t *testing.T) {
	root := t.TempDir()
	dir := source(t, root)
	skills, err := SkillsIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(skills) != 3 || skills[0].Name != "cr" || skills[1].Name != "plan" || skills[2].Name != "status" {
		t.Fatalf("skills %+v", skills)
	}
	if skills[0].Description != "Prepare and publish a pull request" || skills[1].Description != "Build a spec" || skills[2].Description != "" {
		t.Fatalf("descriptions %+v", skills)
	}
	// A directory of skills, without a skills directory, is a source too.
	direct, err := SkillsIn(filepath.Join(dir, "skills"))
	if err != nil || len(direct) != 3 || direct[0].Dir != filepath.Join(dir, "skills", "cr") {
		t.Fatalf("direct %+v (%v)", direct, err)
	}
	for _, bad := range []string{"relative", filepath.Join(root, "missing"), filepath.Join(dir, "skills", "cr", "SKILL.md")} {
		if _, err := SkillsIn(bad); err == nil {
			t.Fatalf("%s was read as a source", bad)
		}
	}
}

// The skills the person chose in a source reach every subscription of both
// providers, as links to the source: its update is theirs. A skill not
// chosen reaches none, and the source is never written.
func TestChosenSkillsOfASourceReachEverySubscription(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	dir := source(t, root)
	chosen := SkillSource{Path: dir, Skills: []string{"cr", "plan", "gone"}}
	claude, codex := profile(root, "claude-a", "claude"), profile(root, "codex-a", "codex")
	for _, p := range []Profile{claude, codex} {
		if err := os.MkdirAll(p.Home, 0700); err != nil {
			t.Fatal(err)
		}
		report, err := Share(store, p, Personal{}, chosen)
		if err != nil {
			t.Fatal(err)
		}
		if p.ID == claude.ID && report.Sources != 2 {
			t.Fatalf("report %+v", report)
		}
		linkedTo(t, filepath.Join(p.Home, "skills", "cr"), filepath.Join(store, "skills", "cr"))
		absent(t, filepath.Join(p.Home, "skills", "status"))
		absent(t, filepath.Join(p.Home, "skills", "gone"))
	}
	linkedTo(t, filepath.Join(store, "skills", "cr"), filepath.Join(dir, "skills", "cr"))
	// The source's update is read at once.
	put(t, filepath.Join(dir, "skills", "plan", "SKILL.md"), "a newer plan", time.Now())
	if got := read(t, filepath.Join(codex.Home, "skills", "plan", "SKILL.md")); got != "a newer plan" {
		t.Fatalf("plan %q", got)
	}
	if list, _ := os.ReadDir(filepath.Join(dir, "skills", "cr")); len(list) != 1 {
		t.Fatalf("the source was written: %v", list)
	}
}

// A skill no longer chosen, no longer offered, or of a source the person
// removed leaves every subscription at its next agent start; a skill a
// subscription wrote itself stays.
func TestASkillNoLongerChosenLeavesEverySubscription(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	dir := source(t, root)
	a, b := profile(root, "claude-a", "claude"), profile(root, "claude-b", "claude")
	put(t, filepath.Join(a.Home, "skills", "deploy", "SKILL.md"), "the subscription's own", time.Now())
	if err := os.MkdirAll(b.Home, 0700); err != nil {
		t.Fatal(err)
	}
	share := func(sources ...SkillSource) {
		t.Helper()
		for _, p := range []Profile{a, b} {
			if _, err := Share(store, p, Personal{}, sources...); err != nil {
				t.Fatal(err)
			}
		}
	}
	share(SkillSource{Path: dir, Skills: []string{"cr", "plan", "status"}})
	share(SkillSource{Path: dir, Skills: []string{"cr", "status"}})
	for _, p := range []Profile{a, b} {
		absent(t, filepath.Join(p.Home, "skills", "plan"))
		linkedTo(t, filepath.Join(p.Home, "skills", "cr"), filepath.Join(store, "skills", "cr"))
	}
	// The source drops a skill.
	if err := os.RemoveAll(filepath.Join(dir, "skills", "status")); err != nil {
		t.Fatal(err)
	}
	share(SkillSource{Path: dir, Skills: []string{"cr", "status"}})
	absent(t, filepath.Join(store, "skills", "status"))
	absent(t, filepath.Join(b.Home, "skills", "status"))
	// The source cannot be read for a while: nothing of it is linked, and
	// it is linked again once it can be.
	if err := os.Rename(dir, dir+".moved"); err != nil {
		t.Fatal(err)
	}
	share(SkillSource{Path: dir, Skills: []string{"cr"}})
	absent(t, filepath.Join(b.Home, "skills", "cr"))
	if err := os.Rename(dir+".moved", dir); err != nil {
		t.Fatal(err)
	}
	share(SkillSource{Path: dir, Skills: []string{"cr"}})
	linkedTo(t, filepath.Join(b.Home, "skills", "cr"), filepath.Join(store, "skills", "cr"))
	// The person removes the source.
	share()
	for _, p := range []Profile{a, b} {
		absent(t, filepath.Join(p.Home, "skills", "cr"))
		if got := read(t, filepath.Join(p.Home, "skills", "deploy", "SKILL.md")); got != "the subscription's own" {
			t.Fatalf("deploy %q", got)
		}
	}
	absent(t, filepath.Join(store, skillSourceManifest))
	if got := read(t, filepath.Join(dir, "skills", "cr", "SKILL.md")); got == "" {
		t.Fatal("the source's skill was removed with its link")
	}
}

// A name belongs first to the person's own skill, then to a skill a
// subscription wrote: a source's skill of that name is not linked, and gives
// the name back to a skill the person adds later.
func TestASourceNeverTakesTheNameOfThePersonsOwnSkill(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	dir := source(t, root)
	own := filepath.Join(root, "home", ".claude")
	now := time.Now()
	put(t, filepath.Join(own, "skills", "plan", "SKILL.md"), "my plan", now)
	p := profile(root, "claude-a", "claude")
	put(t, filepath.Join(p.Home, "skills", "status", "SKILL.md"), "the subscription's status", now)
	chosen := SkillSource{Path: dir, Skills: []string{"cr", "plan", "status"}}
	report, err := Share(store, p, Personal{Claude: own}, chosen)
	if err != nil {
		t.Fatal(err)
	}
	if report.Sources != 1 || len(report.Skipped) != 2 {
		t.Fatalf("report %+v", report)
	}
	if got := read(t, filepath.Join(p.Home, "skills", "plan", "SKILL.md")); got != "my plan" {
		t.Fatalf("plan %q", got)
	}
	if got := read(t, filepath.Join(p.Home, "skills", "status", "SKILL.md")); got != "the subscription's status" {
		t.Fatalf("status %q", got)
	}
	// The second start finds the subscription's skill in the store.
	if report, err = Share(store, p, Personal{Claude: own}, chosen); err != nil || report.Sources != 0 {
		t.Fatalf("report %+v (%v)", report, err)
	}
	if got := read(t, filepath.Join(p.Home, "skills", "status", "SKILL.md")); got != "the subscription's status" {
		t.Fatalf("status %q", got)
	}
	// The person writes their own cr: theirs replaces the source's.
	put(t, filepath.Join(own, "skills", "cr", "SKILL.md"), "my cr", now)
	if _, err = Share(store, p, Personal{Claude: own}, chosen); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(p.Home, "skills", "cr", "SKILL.md")); got != "my cr" {
		t.Fatalf("cr %q", got)
	}
	linkedTo(t, filepath.Join(store, "skills", "cr"), filepath.Join(own, "skills", "cr"))
}
