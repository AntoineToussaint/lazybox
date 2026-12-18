package accounts

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
		report, err := ShareWith(store, p, Personal{}, Skills{Owner: root, Sources: []SkillSource{chosen}})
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
			if _, err := ShareWith(store, p, Personal{}, Skills{Owner: root, Sources: sources}); err != nil {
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
	report, err := ShareWith(store, p, Personal{Claude: own}, Skills{Owner: root, Sources: []SkillSource{chosen}})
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
	if report, err = ShareWith(store, p, Personal{Claude: own}, Skills{Owner: root, Sources: []SkillSource{chosen}}); err != nil || report.Sources != 0 {
		t.Fatalf("report %+v (%v)", report, err)
	}
	if got := read(t, filepath.Join(p.Home, "skills", "status", "SKILL.md")); got != "the subscription's status" {
		t.Fatalf("status %q", got)
	}
	// The person writes their own cr: theirs replaces the source's.
	put(t, filepath.Join(own, "skills", "cr", "SKILL.md"), "my cr", now)
	if _, err = ShareWith(store, p, Personal{Claude: own}, Skills{Owner: root, Sources: []SkillSource{chosen}}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(p.Home, "skills", "cr", "SKILL.md")); got != "my cr" {
		t.Fatalf("cr %q", got)
	}
	linkedTo(t, filepath.Join(store, "skills", "cr"), filepath.Join(own, "skills", "cr"))
}

// Whichever provider's agent starts first, a skill the person keeps for
// either provider keeps its name: the source's is never installed under it.
func TestThePersonsSkillOfEitherProviderKeepsItsNameInBothLaunchOrders(t *testing.T) {
	for _, first := range []string{"claude", "codex"} {
		t.Run(first+" first", func(t *testing.T) {
			root := t.TempDir()
			store := SharedStore(root)
			dir := source(t, root)
			personal := Personal{Claude: filepath.Join(root, "home", ".claude"), Codex: filepath.Join(root, "home", ".codex")}
			// Only Claude's configuration has plan; only Codex's has status.
			put(t, filepath.Join(personal.Claude, "skills", "plan", "SKILL.md"), "my plan", time.Now())
			put(t, filepath.Join(personal.Codex, "skills", "status", "SKILL.md"), "my status", time.Now())
			chosen := Skills{Owner: root, Sources: []SkillSource{{Path: dir, Skills: []string{"cr", "plan", "status"}}}}
			profiles := map[string]Profile{"claude": profile(root, "claude-a", "claude"), "codex": profile(root, "codex-a", "codex")}
			order := []string{first, map[string]string{"claude": "codex", "codex": "claude"}[first]}
			for _, provider := range append(order, order...) {
				p := profiles[provider]
				if err := os.MkdirAll(p.Home, 0700); err != nil {
					t.Fatal(err)
				}
				if _, err := ShareWith(store, p, personal, chosen); err != nil {
					t.Fatal(err)
				}
				for name, mine := range map[string]string{"plan": "my plan", "status": "my status"} {
					data, err := os.ReadFile(filepath.Join(p.Home, "skills", name, "SKILL.md"))
					if err == nil && string(data) != mine {
						t.Fatalf("after %s started, %s reads the source's %s: %q", provider, p.ID, name, data)
					}
				}
			}
			for _, p := range profiles {
				for name, mine := range map[string]string{"plan": "my plan", "status": "my status"} {
					if got := read(t, filepath.Join(p.Home, "skills", name, "SKILL.md")); got != mine {
						t.Fatalf("%s: %s %q", p.ID, name, got)
					}
				}
				linkedTo(t, filepath.Join(p.Home, "skills", "cr"), filepath.Join(store, "skills", "cr"))
			}
		})
	}
}

// A source is someone else's checkout: a SKILL.md that is a link to a
// device or a pipe is not opened, a huge one is read only at its top, and a
// directory with too many entries is refused rather than listed in part.
func TestDiscoveryIsBoundedAndReadsOnlyRegularFiles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "team")
	put(t, filepath.Join(dir, "skills", "real", "SKILL.md"), "---\ndescription: real\n---\n", time.Now())
	for name, target := range map[string]string{"device": "/dev/zero", "dangling": filepath.Join(root, "nowhere")} {
		if err := os.MkdirAll(filepath.Join(dir, "skills", name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "skills", name, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "skills", "folder", "SKILL.md"), 0700); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "skills", "notes.md"), "a file, not a skill", time.Now())
	// Larger than what is read, its description past the bound.
	put(t, filepath.Join(dir, "skills", "huge", "SKILL.md"), "---\n"+strings.Repeat("# filler\n", maxSkillFrontMatter/8)+"description: late\n---\n", time.Now())
	skills, err := SkillsIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(skills) != 2 || skills[0].Name != "huge" || skills[0].Description != "" || skills[1].Name != "real" || skills[1].Description != "real" {
		t.Fatalf("skills %+v", skills)
	}
	crowded := filepath.Join(root, "crowded")
	for i := 0; i <= maxSourceEntries; i++ {
		if err := os.MkdirAll(filepath.Join(crowded, "skills", "s"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+strings.Repeat("y", i/26)), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := SkillsIn(crowded); err == nil {
		t.Fatal("a directory with too many entries was listed")
	}
}

// A source whose skills cannot be read for now is an error, not an empty
// source: its links leave, its choices are the caller's to keep.
func TestAnUnreadableSourceIsAnErrorNotAnEmptySource(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every directory")
	}
	root := t.TempDir()
	dir := source(t, root)
	for _, locked := range []string{filepath.Join(dir, "skills"), filepath.Join(dir, "skills", "cr")} {
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		skills, err := SkillsIn(dir)
		if chmodErr := os.Chmod(locked, 0700); chmodErr != nil {
			t.Fatal(chmodErr)
		}
		if err == nil {
			t.Fatalf("%s unreadable: listed %+v", locked, skills)
		}
		if strings.Contains(err.Error(), root) {
			t.Fatalf("the problem repeats the path: %v", err)
		}
	}
}

// A link that could not be removed stays recorded: the next agent start
// removes it, and until then it is still known as a source's link.
func TestALinkThatCouldNotBeRemovedIsRemovedAtTheNextStart(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes every directory")
	}
	root := t.TempDir()
	store := SharedStore(root)
	dir := source(t, root)
	p := profile(root, "claude-a", "claude")
	if err := os.MkdirAll(p.Home, 0700); err != nil {
		t.Fatal(err)
	}
	chosen := func(names ...string) Skills {
		return Skills{Owner: root, Sources: []SkillSource{{Path: dir, Skills: names}}}
	}
	if _, err := ShareWith(store, p, Personal{}, chosen("cr", "plan")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(store, "skills"), 0500); err != nil {
		t.Fatal(err)
	}
	_, err := ShareWith(store, p, Personal{}, chosen("cr"))
	if chmodErr := os.Chmod(filepath.Join(store, "skills"), 0700); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if err == nil {
		t.Fatal("a removal that failed was not reported")
	}
	linkedTo(t, filepath.Join(store, "skills", "plan"), filepath.Join(dir, "skills", "plan"))
	if !strings.Contains(read(t, filepath.Join(store, skillSourceManifest)), `"plan"`) {
		t.Fatal("the link that stayed is no longer recorded")
	}
	if _, err := ShareWith(store, p, Personal{}, chosen("cr")); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(store, "skills", "plan"))
	absent(t, filepath.Join(p.Home, "skills", "plan"))
	if strings.Contains(read(t, filepath.Join(store, skillSourceManifest)), `"plan"`) {
		t.Fatal("the removed link is still recorded")
	}
	// A recorded link the person replaced with a skill of the same name is
	// no longer a source's: it is left and forgotten.
	if err := os.Remove(filepath.Join(store, "skills", "cr")); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(store, "skills", "cr", "SKILL.md"), "written since", time.Now())
	if _, err := ShareWith(store, p, Personal{}, chosen()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(p.Home, "skills", "cr", "SKILL.md")); got != "written since" {
		t.Fatalf("cr %q", got)
	}
	absent(t, filepath.Join(store, skillSourceManifest))
}

// Runners that share one subscription store (Dev, Working) keep their own
// settings: a link stays while any of them wants it, a Runner that chose
// nothing removes nothing, and the links of a Runner whose state is gone go.
func TestRunnersSharingAStoreKeepEachOthersSkills(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	dir := source(t, root)
	dev, working := filepath.Join(root, "dev"), filepath.Join(root, "working")
	for _, state := range []string{dev, working} {
		if err := os.MkdirAll(state, 0700); err != nil {
			t.Fatal(err)
		}
	}
	p := profile(root, "claude-a", "claude")
	if err := os.MkdirAll(p.Home, 0700); err != nil {
		t.Fatal(err)
	}
	start := func(owner string, names ...string) {
		t.Helper()
		chosen := Skills{Owner: owner}
		if names != nil {
			chosen.Sources = []SkillSource{{Path: dir, Skills: names}}
		}
		if _, err := ShareWith(store, p, Personal{}, chosen); err != nil {
			t.Fatal(err)
		}
	}
	has := func(name string, want bool) {
		t.Helper()
		_, err := os.Stat(filepath.Join(p.Home, "skills", name, "SKILL.md"))
		if (err == nil) != want {
			t.Fatalf("%s reaches the subscription: %v, want %v", name, err == nil, want)
		}
	}
	start(dev, "cr", "plan")
	// Working chose nothing: Dev's skills stay, start after start.
	start(working)
	start(dev, "cr", "plan")
	start(working)
	has("cr", true)
	has("plan", true)
	// A Runner without a name (one that knows no skill sources) removes nothing.
	if _, err := Share(store, p, Personal{}); err != nil {
		t.Fatal(err)
	}
	has("cr", true)
	// Both want cr; Working also wants status.
	start(working, "cr", "status")
	has("status", true)
	// Dev drops everything: what Working wants stays, the rest goes.
	start(dev)
	has("cr", true)
	has("status", true)
	has("plan", false)
	// Working's state is deleted: its links go at the next start of any Runner.
	if err := os.RemoveAll(working); err != nil {
		t.Fatal(err)
	}
	start(dev)
	has("cr", false)
	has("status", false)
	absent(t, filepath.Join(store, skillSourceManifest))
}

// A link the person made themselves to a team skill is theirs: choosing and
// then dropping that skill in Settings never removes it.
func TestALinkThePersonMadeIsNeverAdoptedOrRemoved(t *testing.T) {
	root := t.TempDir()
	store := SharedStore(root)
	dir := source(t, root)
	p := profile(root, "claude-a", "claude")
	if err := os.MkdirAll(p.Home, 0700); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(store, "skills", "cr")
	if err := os.MkdirAll(filepath.Dir(mine), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "skills", "cr"), mine); err != nil {
		t.Fatal(err)
	}
	chosen := func(names ...string) Skills {
		return Skills{Owner: root, Sources: []SkillSource{{Path: dir, Skills: names}}}
	}
	report, err := ShareWith(store, p, Personal{}, chosen("cr", "plan"))
	if err != nil || report.Sources != 1 {
		t.Fatalf("report %+v (%v)", report, err)
	}
	if strings.Contains(read(t, filepath.Join(store, skillSourceManifest)), `"cr"`) {
		t.Fatal("the person's own link was recorded as a source's")
	}
	for _, next := range []Skills{chosen("plan"), chosen(), {Owner: root}} {
		if _, err := ShareWith(store, p, Personal{}, next); err != nil {
			t.Fatal(err)
		}
		linkedTo(t, mine, filepath.Join(dir, "skills", "cr"))
		linkedTo(t, filepath.Join(p.Home, "skills", "cr"), mine)
	}
	absent(t, filepath.Join(store, "skills", "plan"))
}

// A link is recorded before it is made. When the record cannot be saved, no
// new link is made, so a skill dropped before the next start is not left
// with agents for good; and a link that could not be made is made later.
func TestNoLinkIsMadeWithoutItsRecord(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes every directory")
	}
	root := t.TempDir()
	store := SharedStore(root)
	dir := source(t, root)
	p := profile(root, "claude-a", "claude")
	for _, made := range []string{p.Home, filepath.Join(store, "skills")} {
		if err := os.MkdirAll(made, 0700); err != nil {
			t.Fatal(err)
		}
	}
	chosen := func(names ...string) Skills {
		return Skills{Owner: root, Sources: []SkillSource{{Path: dir, Skills: names}}}
	}
	// The lock file exists already; the store itself takes no new file.
	if _, err := ShareWith(store, p, Personal{}, Skills{Owner: root}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(store, 0500); err != nil {
		t.Fatal(err)
	}
	_, err := ShareWith(store, p, Personal{}, chosen("cr"))
	if chmodErr := os.Chmod(store, 0700); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if err == nil {
		t.Fatal("a record that could not be saved was not reported")
	}
	absent(t, filepath.Join(store, "skills", "cr"))
	absent(t, filepath.Join(p.Home, "skills", "cr"))
	// Dropped before the next start: nothing was left behind to withdraw.
	if _, err := ShareWith(store, p, Personal{}, chosen()); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(p.Home, "skills", "cr"))
	// The record is saved but the link cannot be made: the next start makes it.
	if err := os.Chmod(filepath.Join(store, "skills"), 0500); err != nil {
		t.Fatal(err)
	}
	_, err = ShareWith(store, p, Personal{}, chosen("plan"))
	if chmodErr := os.Chmod(filepath.Join(store, "skills"), 0700); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if err == nil || !strings.Contains(read(t, filepath.Join(store, skillSourceManifest)), `"plan"`) {
		t.Fatalf("a link that could not be made: %v", err)
	}
	absent(t, filepath.Join(store, "skills", "plan"))
	if _, err := ShareWith(store, p, Personal{}, chosen("plan")); err != nil {
		t.Fatal(err)
	}
	linkedTo(t, filepath.Join(p.Home, "skills", "plan"), filepath.Join(store, "skills", "plan"))
	// And dropped while it was only recorded, the record goes.
	if _, err := ShareWith(store, p, Personal{}, chosen()); err != nil {
		t.Fatal(err)
	}
	absent(t, filepath.Join(store, skillSourceManifest))
}
