package power

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sum(data string) string {
	s := sha256.Sum256([]byte(data))
	return hex.EncodeToString(s[:])
}

// The catalog lists the examples #300 took out of the catalog, none of which
// Lazybox ships now, and every example it ships with this build's files as
// one of its versions: an example changed without regenerating the catalog
// fails here.
func TestShippedCatalogIsCurrent(t *testing.T) {
	catalog, err := parseShippedCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"cost-dashboard", "disk-cleanup", "edit-messages", "handoff-brief", "mailbox", "model-catalog", "onepassword", "pr-explainer", "preview-desk", "release-watch", "reminders", "runner-radar", "workspace-bootstrap"} {
		entry, ok := catalog.Extensions[id]
		if !ok || len(entry.Files[ExtensionManifestName]) == 0 {
			t.Errorf("%s: no shipped manifest in the catalog", id)
		}
	}
	_, current := bundled()
	for _, x := range ExtensionExamples() {
		if entry, ok := catalog.Extensions[x.ID]; !ok || !entry.shippedVersion(current[x.ID]) {
			t.Errorf("shipped_extensions.json does not list the files of %s as this build embeds them: run `node scripts/shipped-extensions.mjs` (after rebasing on main) and commit the catalog", x.ID)
		}
		data, _ := extensionAssets.ReadFile("extensions/examples/" + x.ID + "/" + ExtensionManifestName)
		if m, _, _ := ParseExtension(data); m.Author != lazyboxAuthor {
			t.Errorf("%s names %q as its author: a retired copy of it would not be recognised", x.ID, m.Author)
		}
	}
	// A person's extension starts from the starter: it must not look like Lazybox's.
	data, _ := extensionAssets.ReadFile("extensions/starter/" + ExtensionManifestName)
	if m, _, _ := ParseExtension(data); m.Author == lazyboxAuthor {
		t.Error("the starter names Lazybox as its author")
	}
}

func TestRetireUnshippedExtensions(t *testing.T) {
	const manifest = "name: Mailbox\nversion: 1.0.0\npanels: [{id: main, title: Mailbox, entry: index.html}]\ngrants: [read:attention]\n"
	const page = "<!doctype html><p>mailbox</p>"
	const reminders = "name: Reminders\nversion: 1.0.0\npanels: [{id: main, title: Reminders, entry: index.html}]\n"
	catalog, _ := json.Marshal(map[string]any{"extensions": map[string]any{
		"mailbox":        map[string]any{"files": map[string][]string{ExtensionManifestName: {sum(manifest)}, "index.html": {sum("older page"), sum(page)}}},
		"cost-dashboard": map[string]any{"files": map[string][]string{ExtensionManifestName: {sum("name: Cost dashboard, as committed\n")}}},
		"reminders":      map[string]any{"files": map[string][]string{ExtensionManifestName: {sum(reminders)}, "index.html": {sum(page)}}},
		"release-watch":  map[string]any{"files": map[string][]string{ExtensionManifestName: {sum("name: Release watch\n")}, "index.html": {sum("<!doctype html><p>hi</p>")}}, "starterShared": []string{sum("<!doctype html><p>hi</p>")}},
	}})
	saved := shippedFiles
	shippedFiles = catalog
	t.Cleanup(func() { shippedFiles = saved })

	root := t.TempDir()
	dir, state := filepath.Join(root, "extensions"), filepath.Join(root, "state", "extensions.json")
	// A copy as Lazybox shipped it, approved and open in a panel.
	writeExtension(t, dir, "mailbox", manifest)
	if err := os.WriteFile(filepath.Join(dir, "mailbox", "index.html"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	// One the person changed.
	writeExtension(t, dir, "reminders", reminders)
	if err := os.WriteFile(filepath.Join(dir, "reminders", "index.html"), []byte("<!doctype html><p>my reminders</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The person's own, under a retired example's name: only the starter's bytes match.
	writeExtension(t, dir, "release-watch", "name: My release watch\npanels: [{id: main, title: Mine, entry: index.html}]\n")
	// A copy from before the repository's history: no byte matches, but Lazybox wrote it.
	writeExtension(t, dir, "cost-dashboard", "name: Cost dashboard\nauthor: Lazybox\npanels: [{id: main, title: Costs, entry: index.html}]\n")
	// The person's own, and one Lazybox still ships.
	writeExtension(t, dir, "mine", "name: Mine\npanels: [{id: main, title: Mine, entry: index.html}]\n")
	if _, err := WriteExtension(dir, "agent-board", "", "agent-board"); err != nil {
		t.Fatal(err)
	}

	e := NewExtensions(dir, state)
	t.Cleanup(e.Close)
	info, _ := e.Snapshot().Find("mailbox")
	if _, err := e.Approve("mailbox", info.Manifest.Grants, info.Manifest.Hosts); err != nil {
		t.Fatal(err)
	}
	session, err := e.Open("mailbox", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Approve("reminders", nil, nil); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	retired, err := e.RetireUnshipped(now)
	if err != nil {
		t.Fatal(err)
	}
	if len(retired) != 3 || retired[0].ID != "cost-dashboard" || !retired[0].Edited || retired[1].ID != "mailbox" || retired[1].Edited || retired[1].KeptAt != "" || retired[2].ID != "reminders" || !retired[2].Edited {
		t.Fatalf("retired %+v", retired)
	}
	kept := filepath.Join(dir, RetiredExtensionsDir, "reminders-2026-12-07")
	if retired[2].KeptAt != kept || retired[0].KeptAt != filepath.Join(dir, RetiredExtensionsDir, "cost-dashboard-2026-12-07") {
		t.Fatalf("kept at %q, %q", retired[2].KeptAt, retired[0].KeptAt)
	}
	if data, err := os.ReadFile(filepath.Join(kept, "index.html")); err != nil || !strings.Contains(string(data), "my reminders") {
		t.Fatalf("the edited folder was not kept: %v %q", err, data)
	}
	for _, id := range []string{"mailbox", "reminders", "cost-dashboard"} {
		if _, err := os.Stat(filepath.Join(dir, id)); !os.IsNotExist(err) {
			t.Fatalf("%s folder left: %v", id, err)
		}
	}
	snap := e.Snapshot()
	for _, id := range []string{"release-watch", "mine", "agent-board"} {
		if _, ok := snap.Find(id); !ok {
			t.Fatalf("%s was removed", id)
		}
	}
	if len(snap.Extensions) != 3 {
		t.Fatalf("the kept folder is listed as an extension: %+v", snap.Extensions)
	}
	if len(snap.Retired) != 3 {
		t.Fatalf("snapshot retired %+v", snap.Retired)
	}
	if _, _, err := e.Scope(session.Credential); err == nil {
		t.Fatal("the retired extension's open panel kept its credential")
	}
	data, _ := os.ReadFile(state)
	if strings.Contains(string(data), "mailbox") || strings.Contains(string(data), "reminders") {
		t.Fatalf("approvals kept: %s", data)
	}

	// The next start retires nothing more, and still reports what it did.
	again := NewExtensions(dir, state)
	t.Cleanup(again.Close)
	if more, err := again.RetireUnshipped(now.Add(time.Hour)); err != nil || len(more) != 0 {
		t.Fatalf("second start: %v %+v", err, more)
	}
	if got := again.Snapshot().Retired; len(got) != 3 || got[2].KeptAt != kept {
		t.Fatalf("after restart retired %+v", got)
	}
}

// Source installs must remain eligible for upgrades before their branch merges.
func TestShippedCatalogRetainsTheaterSourceInstalls(t *testing.T) {
	catalog, err := parseShippedCatalog()
	if err != nil {
		t.Fatal(err)
	}
	prior := []map[string]string{
		{ // 17d70926
			"extension.yaml": "cc2f3cb27190836c0c8b4412c84036e412a2566d0a14985943c3aade30779526",
			"index.html":     "3c9760fd1841fabb33e2fc37dab1af64816e62511d5153cb8f9886af8d294917",
			"preview.jpg":    "14236724dff8f5b6fc71bacb236f9f0087b684b8db1ba369e1bb88a51530936e",
			"theater.css":    "594825ea815f1b863aeea7fce5fcfed2a0f8d8239407862f4d07761f770c75e7",
			"theater.js":     "6be56787169718e2f4b13a6c8e61e8d4877945ece60bbcb218f5210f2600bef7",
		},
		{ // 476cf684
			"extension.yaml": "cc2f3cb27190836c0c8b4412c84036e412a2566d0a14985943c3aade30779526",
			"index.html":     "a1cc04aa42fbe27f97980ef9b7a3380c47fbfdd2bb9eba14427c08064abc89e9",
			"preview.jpg":    "6b8c0f298d768a3a5427cb06b8bc724f83f194c663cafe6ae2103039f43f374b",
			"theater.css":    "765ebc8431147fd513af76f9d2c502b61bd0d8b6b6949116211e729a48098dd8",
			"theater.js":     "3205f272a10c06dfc69cee894c9be794913e39495a578534bbdfd389c8cb3667",
		},
	}
	for _, files := range prior {
		if !catalog.Extensions["agent-theater"].shippedVersion(files) {
			t.Fatal("source-installed Theater is no longer recognized for upgrade")
		}
	}
}
