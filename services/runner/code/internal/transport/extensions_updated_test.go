package transport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// The app learns what the Runner updated, to say so once in Settings, and
// which installed copy is an edited one with a shipped version on offer.
func TestExtensionsCarryWhatWasUpdated(t *testing.T) {
	out := wireExtensions(power.ExtensionsSnapshot{
		Updated:    []power.UpdatedExtension{{ID: "clone-me", OldName: "Clone Me", OldVersion: "1.1.0", Name: "Know Me", Version: "1.2.0", NeedsApproval: true, UpdatedAt: 10}},
		Extensions: []power.ExtensionInfo{{ID: "agent-board", ShippedUpdate: &power.ShippedUpdate{Name: "Agent board", Version: "2.0.0"}}, {ID: "mine"}},
	})
	if len(out.Updated) != 1 || out.Updated[0].OldName != "Clone Me" || out.Updated[0].Name != "Know Me" || out.Updated[0].OldVersion != "1.1.0" || out.Updated[0].Version != "1.2.0" || !out.Updated[0].NeedsApproval || out.Updated[0].UpdatedAtUnixMillis != 10 {
		t.Fatalf("updated %+v", out.Updated)
	}
	if u := out.Extensions[0].ShippedUpdate; u == nil || u.Name != "Agent board" || u.Version != "2.0.0" || out.Extensions[1].ShippedUpdate != nil {
		t.Fatalf("shipped update %+v %+v", u, out.Extensions[1].ShippedUpdate)
	}
}

// An edited copy is shown how it differs from the shipped version and
// replaced only when asked, the edited copy kept and the approval with it.
func TestReplaceAnEditedExtensionWithTheShippedVersion(t *testing.T) {
	s, _ := collectionService(t)
	ctx := context.Background()
	approveWorkflow(t, s, "clone-me", power.GrantClone)
	manifest := filepath.Join(s.Bench.Extensions().Dir(), "clone-me", power.ExtensionManifestName)
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(strings.Replace(string(data), "name: Know Me", "name: My Clone", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListExtensions(ctx, &pb.ListExtensionsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if u := list.Extensions[0].ShippedUpdate; u == nil || u.Name != "Know Me" {
		t.Fatalf("the edited copy is not marked: %+v", list.Extensions[0])
	}
	diff, err := s.DiffShippedExtension(ctx, &pb.DiffShippedExtensionRequest{Id: "clone-me"})
	if err != nil || len(diff.Files) != 1 || diff.Files[0].Path != power.ExtensionManifestName || !strings.Contains(diff.Files[0].Installed, "My Clone") || !strings.Contains(diff.Files[0].Shipped, "name: Know Me") || diff.Name != "Know Me" {
		t.Fatalf("diff %v %+v", err, diff)
	}
	list, err = s.InstallExampleExtension(ctx, &pb.InstallExampleExtensionRequest{Example: "clone-me", ReplaceEdited: true})
	if err != nil {
		t.Fatal(err)
	}
	if e := list.Extensions[0]; e.Name != "Know Me" || e.ShippedUpdate != nil || e.State != power.ExtensionEnabled {
		t.Fatalf("after replacing %+v", e)
	}
	kept, _ := filepath.Glob(filepath.Join(s.Bench.Extensions().Dir(), power.RetiredExtensionsDir, "clone-me-*", power.ExtensionManifestName))
	if len(kept) != 1 {
		t.Fatalf("the edited copy was not kept: %v", kept)
	}
	if _, err := s.DiffShippedExtension(ctx, &pb.DiffShippedExtensionRequest{Id: "mine"}); err == nil {
		t.Fatal("a diff for an extension Lazybox does not ship")
	}
}

// Use a standalone catalog so only this test controls watcher ticks.
func TestExtensionPollUsesTheRunnerScan(t *testing.T) {
	dir := t.TempDir()
	catalog := power.NewExtensions(dir, filepath.Join(t.TempDir(), "approvals.json"))
	first := listExtensions(catalog, "")
	if err := os.Mkdir(filepath.Join(dir, "incoming"), 0o700); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if next := listExtensions(catalog, first.CatalogToken); next.CatalogToken != first.CatalogToken || len(next.Extensions) != 0 {
			t.Fatal("a window poll scanned the filesystem independently of the Runner")
		}
	}
	catalog.Reload()
	next := listExtensions(catalog, first.CatalogToken)
	if next.CatalogToken == first.CatalogToken || len(next.Extensions) != 1 || next.Extensions[0].Id != "incoming" {
		t.Fatalf("did not return the new revision: %v", next.Extensions)
	}
}

// Measure the hot poll separately from a full disk refresh on the same catalog.
func BenchmarkExtensionCatalog(b *testing.B) {
	dir := b.TempDir()
	for _, example := range power.ExtensionExamples() {
		if _, err := power.WriteExtension(dir, example.ID, "", example.ID); err != nil {
			b.Fatal(err)
		}
	}
	extensions := power.NewExtensions(dir, filepath.Join(b.TempDir(), "extensions.json"))
	known := listExtensions(extensions, "").CatalogToken
	if known == "" {
		b.Fatal("expected a catalog token")
	}
	for _, mode := range []struct{ name, token string }{{"poll", known}, {"refresh", ""}} {
		b.Run(mode.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if listExtensions(extensions, mode.token).CatalogToken != known {
					b.Fatal("unchanged catalog changed revision")
				}
			}
		})
	}
}
