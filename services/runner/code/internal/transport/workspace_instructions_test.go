package transport

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestWorkspaceInstructionsExtension(t *testing.T) {
	f := newPowerFixture(t, "")
	ctx, b := f.owner(t), f.service.Bench
	workspaceFile := filepath.Join(f.workspace.Root, "AGENTS.md")
	own, err := b.Collections.Create(ctx, "own-instructions", collections.Spec{Name: "Own instructions"})
	if err != nil {
		t.Fatal(err)
	}
	ownFile := filepath.Join(own.Root, "AGENTS.md")
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	wantFile := func(path, want string) {
		t.Helper()
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("%s: got %q, %v, want %q", path, data, err, want)
		}
	}
	assertAbsent := func(path string) {
		t.Helper()
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s unexpectedly exists: %v", path, err)
		}
	}
	write(ownFile, "Keep this workspace's rules.")
	external := filepath.Join(t.TempDir(), "AGENTS.md")
	write(external, "Verify both repositories.")
	save := func(mode, path, text string) (*pb.ConfigFiles, error) {
		data, err := json.Marshal(runner.WorkspaceInstructions{Mode: mode, Path: path, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return f.client.UpdateConfigFile(ctx, &pb.UpdateConfigFileRequest{Name: runner.WorkspaceInstructionsConfig, Content: string(data)})
	}
	if _, err := save("link", external, ""); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("unapproved setup: %v", err)
	}
	id := "workspace-instructions"
	if _, err := f.client.InstallExampleExtension(ctx, &pb.InstallExampleExtensionRequest{Example: id}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.ApproveExtension(ctx, &pb.ApproveExtensionRequest{Id: id, Grants: []string{power.GrantWorkspaceInstructions}}); err != nil {
		t.Fatal(err)
	}
	assertAbsent(workspaceFile)
	files, err := save("link", external, "")
	if err != nil {
		t.Fatal(err)
	}
	var source runner.WorkspaceInstructions
	for _, file := range files.Files {
		if file.Name == runner.WorkspaceInstructionsConfig {
			if err := json.Unmarshal([]byte(file.Json), &source); err != nil {
				t.Fatal(err)
			}
		}
	}
	if source.Linked != 1 || len(source.Skipped) != 1 || source.Skipped[0] != own.Name {
		t.Fatalf("backfill summary: %+v", source)
	}
	outcomes := map[string]string{}
	for _, row := range source.Workspaces {
		outcomes[row.ID] = row.Status
	}
	if outcomes[f.workspace.Id] != "linked" || outcomes[own.ID] != "skipped" {
		t.Fatalf("workspace statuses: %+v", source.Workspaces)
	}
	wantFile(workspaceFile, "Verify both repositories.")
	if _, err := os.Readlink(workspaceFile); err != nil {
		t.Fatal("expected a symlink:", err)
	}
	later, err := b.Collections.Create(ctx, "future", collections.Spec{Name: "Future workspace"})
	if err != nil {
		t.Fatal(err)
	}
	laterFile := filepath.Join(later.Root, "AGENTS.md")
	write(external, "Regenerate the frontend client.")
	wantFile(workspaceFile, "Regenerate the frontend client.")
	wantFile(laterFile, "Regenerate the frontend client.")
	opened, err := f.client.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: later.ID})
	if err != nil {
		t.Fatal(err)
	}
	e, err := b.Get(opened.Session.Id)
	if err != nil || !strings.Contains(e.Saved.Context, "Regenerate the frontend client.") {
		t.Fatal("new conversation did not get shared instructions")
	}
	write(external, "Run the cross-repo integration suite.")
	if update := b.BriefingUpdate(e); !strings.Contains(update.Text, "Run the cross-repo integration suite.") {
		t.Fatalf("source edit was not included in briefing: %+v", update)
	}
	if _, err = save("managed", "", "One managed file."); err != nil {
		t.Fatal(err)
	}
	wantFile(workspaceFile, "One managed file.")
	wantFile(laterFile, "One managed file.")
	wantFile(external, "Run the cross-repo integration suite.")
	disposable, err := b.Collections.Create(ctx, "disposable", collections.Spec{Name: "Disposable"})
	if err != nil {
		t.Fatal(err)
	}
	wantFile(filepath.Join(disposable.Root, "AGENTS.md"), "One managed file.")
	if _, err = b.Collections.BeginDeletion(ctx, disposable.ID, disposable.Name, false, false, false, b.Active); err != nil {
		t.Fatal("managed links should not require discard consent:", err)
	}
	if _, err = b.Collections.FinishDeletion(ctx, disposable.ID, false, b.Active); err != nil {
		t.Fatal(err)
	}
	wantFile(workspaceFile, "One managed file.")
	archived, err := b.Collections.Create(ctx, "archived", collections.Spec{Name: "Archived workspace"})
	if err != nil {
		t.Fatal(err)
	}
	archivedFile := filepath.Join(archived.Root, "AGENTS.md")
	wantFile(archivedFile, "One managed file.")
	if _, err := b.Collections.Archive(archived.ID, b.Active); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.SetExtensionEnabled(ctx, &pb.SetExtensionEnabledRequest{Id: id}); err != nil {
		t.Fatal(err)
	}
	assertAbsent(workspaceFile)
	assertAbsent(laterFile)
	assertAbsent(archivedFile)
	wantFile(ownFile, "Keep this workspace's rules.")
}
