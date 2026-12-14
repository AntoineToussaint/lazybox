package power

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// withShipped makes the catalog these versions (path → SHA-256) of each
// example, for the test.
func withShipped(t *testing.T, versions map[string][]map[string]string) {
	t.Helper()
	catalog := shippedCatalog{Extensions: map[string]shippedEntry{}}
	for id, list := range versions {
		entry := shippedEntry{Files: map[string][]string{}}
		for _, files := range list {
			for path, sum := range files {
				if !slices.Contains(entry.Files[path], sum) {
					entry.Files[path] = append(entry.Files[path], sum)
				}
			}
		}
		for _, files := range list {
			v := map[string]int{}
			for path, sum := range files {
				v[path] = slices.Index(entry.Files[path], sum)
			}
			entry.Versions = append(entry.Versions, v)
		}
		catalog.Extensions[id] = entry
	}
	saved := shippedCatalogOnce
	shippedCatalogOnce = func() (shippedCatalog, error) { return catalog, nil }
	t.Cleanup(func() { shippedCatalogOnce = saved })
}

func bundledManifest(t *testing.T, id string) string {
	t.Helper()
	data, err := extensionAssets.ReadFile("extensions/examples/" + id + "/" + ExtensionManifestName)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func replaced(t *testing.T, text, old, new string) string {
	t.Helper()
	if !strings.Contains(text, old) {
		t.Fatalf("%q is not in the bundled manifest", old)
	}
	return strings.Replace(text, old, new, 1)
}

// withManifest is the current files of an example with another manifest.
func withManifest(t *testing.T, id, manifest string) map[string]string {
	_, current := bundled()
	files := maps.Clone(current[id])
	files[ExtensionManifestName] = sha256Hex([]byte(manifest))
	return files
}

// installAs writes the bundled example id with this manifest in its place.
func installAs(t *testing.T, dir, id, manifest string) {
	t.Helper()
	if _, err := WriteExtension(dir, id, "", id); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id, ExtensionManifestName), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

func approveAll(t *testing.T, e *Extensions, id string) {
	t.Helper()
	info, _ := e.Snapshot().Find(id)
	if _, err := e.Approve(id, info.Manifest.Grants, info.Manifest.Hosts); err != nil {
		t.Fatal(err)
	}
}

func hidden(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), stagingPrefix) || strings.HasPrefix(entry.Name(), replacedPrefix) {
			out = append(out, entry.Name())
		}
	}
	return out
}

func TestRefreshShippedExtensions(t *testing.T) {
	_, current := bundled()
	board := bundledManifest(t, "agent-board")
	oldBoard := replaced(t, replaced(t, board, "version: 2.0.0", "version: 1.0.0"), "name: Agent board", "name: Mission board")
	planning := bundledManifest(t, "mission-planning")
	oldPlanning := replaced(t, replaced(t, planning, "grants: [read:workspaces, read:sessions, send:messages]", "grants: [read:workspaces, read:sessions]"), "version: 1.1.0", "version: 1.0.0")
	editedClone := replaced(t, bundledManifest(t, "clone-me"), "name: Know Me", "name: My Clone")
	withShipped(t, map[string][]map[string]string{
		"agent-board":           {withManifest(t, "agent-board", oldBoard), current["agent-board"]},
		"mission-planning":      {withManifest(t, "mission-planning", oldPlanning), current["mission-planning"]},
		"clone-me":              {current["clone-me"]},
		"compound-engineering":  {current["compound-engineering"]},
		"subscription-rotation": {current["subscription-rotation"]},
	})

	root := t.TempDir()
	dir, state := filepath.Join(root, "extensions"), filepath.Join(root, "state", "extensions.json")
	// An unedited older version, approved and open in a panel.
	installAs(t, dir, "agent-board", oldBoard)
	// An older version whose successor asks for a grant more.
	installAs(t, dir, "mission-planning", oldPlanning)
	// A copy the person edited.
	installAs(t, dir, "clone-me", editedClone)
	// The version Lazybox ships now.
	if _, err := WriteExtension(dir, "compound-engineering", "", "compound-engineering"); err != nil {
		t.Fatal(err)
	}
	// The person's own, and the person's own under an example's name.
	writeExtension(t, dir, "mine", "name: Mine\npanels: [{id: main, title: Mine, entry: index.html}]\n")
	writeExtension(t, dir, "subscription-rotation", "name: My rotation\npanels: [{id: main, title: Mine, entry: index.html}]\n")
	untouched := map[string]map[string]string{}
	for _, id := range []string{"clone-me", "compound-engineering", "mine", "subscription-rotation"} {
		untouched[id], _, _ = folderSums(filepath.Join(dir, id))
	}

	e := NewExtensions(dir, state)
	t.Cleanup(e.Close)
	for _, id := range []string{"agent-board", "mission-planning", "compound-engineering"} {
		approveAll(t, e, id)
	}
	session, err := e.Open("agent-board", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if u := e.Snapshot().Extensions; u[1].ID != "clone-me" || u[1].ShippedUpdate == nil || u[1].ShippedUpdate.Name != "Know Me" {
		t.Fatalf("the edited copy is not marked: %+v", u[1])
	}

	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	updated, err := e.RefreshShipped(now)
	if err != nil {
		t.Fatal(err)
	}
	want := []UpdatedExtension{
		{ID: "agent-board", OldName: "Mission board", OldVersion: "1.0.0", Name: "Agent board", Version: "2.0.0", UpdatedAt: now.UnixMilli()},
		{ID: "mission-planning", OldName: "Mission Planning", OldVersion: "1.0.0", Name: "Mission Planning", Version: "1.1.0", NeedsApproval: true, UpdatedAt: now.UnixMilli()},
	}
	if !slices.Equal(updated, want) {
		t.Fatalf("updated %+v", updated)
	}
	for _, id := range []string{"agent-board", "mission-planning"} {
		if sums, _, _ := folderSums(filepath.Join(dir, id)); !maps.Equal(sums, current[id]) {
			t.Fatalf("%s holds %v, not the shipped files", id, sums)
		}
	}
	for id, before := range untouched {
		if sums, _, _ := folderSums(filepath.Join(dir, id)); !maps.Equal(sums, before) {
			t.Fatalf("%s was changed", id)
		}
	}
	if left := hidden(t, dir); len(left) > 0 {
		t.Fatalf("left behind %v", left)
	}

	snap := e.Snapshot()
	b, _ := snap.Find("agent-board")
	if b.State != ExtensionEnabled || b.Manifest.Name != "Agent board" || !sameSet(b.ApprovedGrants, []string{"read:missions", "show:conversations"}) {
		t.Fatalf("agent board after its update: %s %+v", b.State, b.ApprovedGrants)
	}
	// What was granted stays granted; the new grant waits for the person.
	p, _ := snap.Find("mission-planning")
	if grants, _ := p.Effective(); p.State != ExtensionReview || !sameSet(p.ApprovedGrants, []string{"read:workspaces", "read:sessions"}) || !sameSet(grants, []string{"read:workspaces", "read:sessions"}) {
		t.Fatalf("mission planning after its update: %s approved %v", p.State, p.ApprovedGrants)
	}
	if c, _ := snap.Find("clone-me"); c.ShippedUpdate == nil || c.ShippedUpdate.Version != "2.0.0" {
		t.Fatalf("clone-me %+v", c.ShippedUpdate)
	}
	for _, id := range []string{"agent-board", "mission-planning", "compound-engineering", "mine", "subscription-rotation"} {
		if x, _ := snap.Find(id); x.ShippedUpdate != nil {
			t.Fatalf("%s is marked as edited", id)
		}
	}
	if _, _, err := e.Scope(session.Credential); err == nil {
		t.Fatal("the updated extension's open panel kept its credential")
	}
	if !slices.Equal(snap.Updated, want) {
		t.Fatalf("snapshot updated %+v", snap.Updated)
	}

	// The next start updates nothing more, and still reports what it did.
	again := NewExtensions(dir, state)
	t.Cleanup(again.Close)
	if more, err := again.RefreshShipped(now.Add(time.Hour)); err != nil || len(more) != 0 {
		t.Fatalf("second start: %v %+v", err, more)
	}
	if got := again.Snapshot().Updated; !slices.Equal(got, want) {
		t.Fatalf("after restart updated %+v", got)
	}
}

// Dev and Working share the extensions folder: the second Runner waits for
// the first and finds the copy current, with nothing moved twice and no error.
func TestRefreshShippedTwoRunnersOneFolder(t *testing.T) {
	_, current := bundled()
	board := bundledManifest(t, "agent-board")
	oldBoard := replaced(t, board, "version: 2.0.0", "version: 1.0.0")
	withShipped(t, map[string][]map[string]string{"agent-board": {withManifest(t, "agent-board", oldBoard), current["agent-board"]}})
	root := t.TempDir()
	dir := filepath.Join(root, "extensions")
	installAs(t, dir, "agent-board", oldBoard)
	dev := NewExtensions(dir, filepath.Join(root, "dev", "extensions.json"))
	working := NewExtensions(dir, filepath.Join(root, "working", "extensions.json"))
	t.Cleanup(dev.Close)
	t.Cleanup(working.Close)
	approveAll(t, dev, "agent-board")
	approveAll(t, working, "agent-board")

	type result struct {
		updated []UpdatedExtension
		err     error
	}
	waiting, second := make(chan struct{}), make(chan result, 1)
	testHookLockWait = func() { close(waiting) }
	// Working starts while Dev is between finding the copy out of date and
	// swapping it.
	testHookBeforeSwap = func(string) {
		testHookBeforeSwap = nil
		go func() {
			updated, err := working.RefreshShipped(time.Now())
			second <- result{updated, err}
		}()
		select {
		case <-waiting:
		case <-time.After(10 * time.Second):
			t.Error("the second Runner did not wait for the folder's lock")
		}
	}
	t.Cleanup(func() { testHookLockWait, testHookBeforeSwap = nil, nil })
	first, err := dev.RefreshShipped(time.Now())
	if err != nil || len(first) != 1 {
		t.Fatalf("first Runner: %v %+v", err, first)
	}
	r := <-second
	if r.err != nil || len(r.updated) != 0 {
		t.Fatalf("second Runner: %v %+v", r.err, r.updated)
	}
	if sums, _, _ := folderSums(filepath.Join(dir, "agent-board")); !maps.Equal(sums, current["agent-board"]) {
		t.Fatal("the folder is not the shipped version")
	}
	if left := hidden(t, dir); len(left) > 0 {
		t.Fatalf("left behind %v", left)
	}
	for _, e := range []*Extensions{dev, working} {
		if b, _ := e.Snapshot().Find("agent-board"); b.State != ExtensionEnabled {
			t.Fatalf("state %s", b.State)
		}
	}
}

// A Runner stopped between the two renames of a swap leaves the old copy
// aside: the next start puts it back, and then updates it.
func TestRefreshShippedRecoversAnInterruptedSwap(t *testing.T) {
	_, current := bundled()
	oldBoard := replaced(t, bundledManifest(t, "agent-board"), "version: 2.0.0", "version: 1.0.0")
	withShipped(t, map[string][]map[string]string{"agent-board": {withManifest(t, "agent-board", oldBoard), current["agent-board"]}})
	dir := filepath.Join(t.TempDir(), "extensions")
	installAs(t, dir, "agent-board", oldBoard)
	if err := os.Rename(filepath.Join(dir, "agent-board"), filepath.Join(dir, replacedPrefix+"agent-board.x1")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, stagingPrefix+"agent-board.x1"), 0o700); err != nil {
		t.Fatal(err)
	}
	e := NewExtensions(dir, filepath.Join(t.TempDir(), "extensions.json"))
	t.Cleanup(e.Close)
	if updated, err := e.RefreshShipped(time.Now()); err != nil || len(updated) != 1 {
		t.Fatalf("%v %+v", err, updated)
	}
	if left := hidden(t, dir); len(left) > 0 {
		t.Fatalf("left behind %v", left)
	}
}

// Replacing an edited copy keeps it in .retired/ and keeps the approval.
func TestReplaceEditedWithShipped(t *testing.T) {
	_, current := bundled()
	withShipped(t, map[string][]map[string]string{"agent-board": {current["agent-board"]}})
	dir := filepath.Join(t.TempDir(), "extensions")
	edited := replaced(t, bundledManifest(t, "agent-board"), "name: Agent board", "name: My board")
	installAs(t, dir, "agent-board", edited)
	e := NewExtensions(dir, filepath.Join(t.TempDir(), "extensions.json"))
	t.Cleanup(e.Close)
	approveAll(t, e, "agent-board")
	session, err := e.Open("agent-board", "", "")
	if err != nil {
		t.Fatal(err)
	}

	next, diff, err := e.ShippedDiff("agent-board")
	if err != nil || next.Name != "Agent board" || len(diff) != 1 || diff[0].Path != ExtensionManifestName || diff[0].Change != "changed" || !strings.Contains(diff[0].Installed, "My board") || !strings.Contains(diff[0].Shipped, "name: Agent board") {
		t.Fatalf("diff %v %+v", err, diff)
	}

	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	snap, err := e.ReplaceWithShipped("agent-board", now)
	if err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(dir, RetiredExtensionsDir, "agent-board-2026-12-07")
	if data, err := os.ReadFile(filepath.Join(kept, ExtensionManifestName)); err != nil || string(data) != edited {
		t.Fatalf("the edited copy was not kept: %v", err)
	}
	b, _ := snap.Find("agent-board")
	if b.ShippedUpdate != nil || b.State != ExtensionEnabled || b.Manifest.Name != "Agent board" {
		t.Fatalf("after replacing: %+v %s", b.ShippedUpdate, b.State)
	}
	if _, _, err := e.Scope(session.Credential); err == nil {
		t.Fatal("the replaced extension's open panel kept its credential")
	}
	// Twice (another window, another Runner) changes nothing more.
	if _, err := e.ReplaceWithShipped("agent-board", now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(kept + "-2"); !os.IsNotExist(err) {
		t.Fatalf("replaced twice: %v", err)
	}
	if _, err := e.ReplaceWithShipped("mine", now); err == nil {
		t.Fatal("replaced an extension Lazybox does not ship")
	}
}

// A refresh replaces the whole folder, so a copy holding a hidden entry the
// person put there (a .git, notes) is never refreshed: it would be deleted.
func TestRefreshShippedLeavesAFolderWithHiddenFiles(t *testing.T) {
	_, current := bundled()
	board := bundledManifest(t, "agent-board")
	oldBoard := replaced(t, replaced(t, board, "version: 2.0.0", "version: 1.0.0"), "name: Agent board", "name: Mission board")
	withShipped(t, map[string][]map[string]string{
		"agent-board": {withManifest(t, "agent-board", oldBoard), current["agent-board"]},
	})
	root := t.TempDir()
	dir, state := filepath.Join(root, "extensions"), filepath.Join(root, "state", "extensions.json")
	installAs(t, dir, "agent-board", oldBoard)
	folder := filepath.Join(dir, "agent-board")
	if err := os.MkdirAll(filepath.Join(folder, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{".git/HEAD": "ref: refs/heads/main\n", ".notes.md": "mine\n"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := NewExtensions(dir, state)
	t.Cleanup(e.Close)
	updated, err := e.RefreshShipped(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(updated) != 0 {
		t.Fatalf("a folder with hidden files was refreshed: %+v", updated)
	}
	for _, name := range []string{".git/HEAD", ".notes.md"} {
		if _, err := os.Stat(filepath.Join(folder, name)); err != nil {
			t.Fatalf("%s is gone: %v", name, err)
		}
	}
	if info, _ := e.Snapshot().Find("agent-board"); info.ShippedUpdate == nil {
		t.Fatalf("the copy is not offered the shipped version: %+v", info)
	}
}

func TestTheaterUpgradeRequiresMessageApproval(t *testing.T) {
	manifests, current := bundled()
	manifest := bundledManifest(t, "agent-theater")
	old := replaced(t, replaced(t, manifest, "version: "+manifests["agent-theater"].Version, "version: 1.0.0"), "  - read:subagent-messages\n", "")
	withShipped(t, map[string][]map[string]string{"agent-theater": {withManifest(t, "agent-theater", old), current["agent-theater"]}})
	root := t.TempDir()
	dir := filepath.Join(root, "extensions")
	installAs(t, dir, "agent-theater", old)
	e := NewExtensions(dir, filepath.Join(root, "state.json"))
	t.Cleanup(e.Close)
	approveAll(t, e, "agent-theater")
	previous, err := e.Open("agent-theater", "", "")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := e.RefreshShipped(time.Now())
	if err != nil || len(updated) != 1 || !updated[0].NeedsApproval {
		t.Fatalf("update: %+v %v", updated, err)
	}
	info, _ := e.Snapshot().Find("agent-theater")
	grants, _ := info.Effective()
	if info.State != ExtensionReview || slices.Contains(grants, GrantReadSubagentMessages) || !slices.Contains(grants, GrantReadSubagentNames) {
		t.Fatalf("unapproved content access: %s %v", info.State, grants)
	}
	if _, _, err := e.Scope(previous.Credential); err == nil {
		t.Fatal("old panel credential survived update")
	}
	approveAll(t, e, "agent-theater")
	info, _ = e.Snapshot().Find("agent-theater")
	grants, _ = info.Effective()
	if !slices.Contains(grants, GrantReadSubagentMessages) {
		t.Fatalf("approved content unavailable: %v", grants)
	}
}
