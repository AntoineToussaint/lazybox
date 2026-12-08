package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
)

// A long conversation ran thousands of commands, many with a script for an
// argument. The evidence a handoff carries stays a bounded summary: the live
// commands, then the most recent, with what was left out counted.
func TestEvidenceCommandsAreBoundedLiveFirstThenRecent(t *testing.T) {
	script := strings.Repeat("echo é; ", 4000)
	all := []commands.Status{}
	for i := range 5000 {
		all = append(all, commands.Status{ID: fmt.Sprintf("done-%04d", i), Done: true, StartedAt: int64(i), Spec: commands.Spec{Title: "test", Cwd: "/work", Argv: []string{"sh", "-c", script}}})
	}
	// A `lazybox run` has no arguments here: its title is its command line.
	all = append(all, commands.Status{ID: "piped", Done: true, StartedAt: 9000, Spec: commands.Spec{Title: "sh -c " + script}})
	// The oldest command of all still runs.
	all = append(all, commands.Status{ID: "server", StartedAt: -1, Spec: commands.Spec{Title: "dev server", Argv: []string{"npm", "run", "dev"}}})
	listed, omitted := evidenceCommands(all)
	data, err := json.Marshal(listed)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > evidenceCommandBytes+2 {
		t.Fatalf("the listed commands take %d bytes, over the %d budget", len(data), evidenceCommandBytes)
	}
	if len(listed) < 10 || omitted != len(all)-len(listed) {
		t.Fatalf("listed %d and omitted %d of %d", len(listed), omitted, len(all))
	}
	if listed[0].ID != "server" {
		t.Fatalf("a running command is not listed first: %q", listed[0].ID)
	}
	if listed[1].ID != "piped" || listed[2].ID != "done-4999" || listed[3].ID != "done-4998" {
		t.Fatalf("finished commands are not listed most recent first: %q, %q, %q", listed[1].ID, listed[2].ID, listed[3].ID)
	}
	if title := listed[1].Spec.Title; len(title) > evidenceArgumentBytes+32 || !strings.HasSuffix(title, "… [shortened]") {
		t.Fatalf("a command line for a title was not shortened: %d bytes", len(title))
	}
	argument := listed[2].Spec.Argv[2]
	if len(argument) > evidenceArgumentBytes+32 || !strings.HasSuffix(argument, "… [shortened]") || !json.Valid(data) || strings.ContainsRune(argument, '�') {
		t.Fatalf("a script argument was not shortened on a character boundary: %d bytes, %q", len(argument), argument[len(argument)-24:])
	}
	// The caller's commands keep their arguments.
	if all[1].Spec.Argv[2] != script {
		t.Fatal("shortening changed the command's own arguments")
	}
	// A short history is listed whole.
	if few, left := evidenceCommands(all[:3]); len(few) != 3 || left != 0 {
		t.Fatalf("a short history lost commands: %d listed, %d omitted", len(few), left)
	}
}

// Every repository's working-tree state together stays within its budget, and
// a state that was cut says so.
func TestEvidenceRevisionsShareOneBudget(t *testing.T) {
	long := strings.Repeat("?? untracked/file\n", 4000)
	revisions := []collections.RevisionEvidence{}
	for i := range 20 {
		revisions = append(revisions, collections.RevisionEvidence{Name: fmt.Sprint("repo", i), Head: "abc", Status: long})
	}
	revisions = append(revisions, collections.RevisionEvidence{Name: "clean", Head: "def", Status: " M one.go"})
	total := 0
	for _, revision := range evidenceRevisions(revisions) {
		total += len(revision.Status)
		if revision.Name == "clean" && (revision.Status != " M one.go" || revision.StatusMayBeTruncated) {
			t.Fatalf("a short state was cut: %+v", revision)
		}
		if revision.Name != "clean" && !revision.StatusMayBeTruncated {
			t.Fatalf("a cut state does not say so: %s", revision.Name)
		}
	}
	if total > evidenceStatusBytes {
		t.Fatalf("working-tree states take %d bytes, over the %d budget", total, evidenceStatusBytes)
	}
	if revisions[0].Status != long {
		t.Fatal("cutting changed the caller's evidence")
	}
}
