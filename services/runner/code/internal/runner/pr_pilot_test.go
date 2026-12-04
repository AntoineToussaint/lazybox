package runner

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	items "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
)

func TestPilotAmbiguousDeliverySurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	store, err := items.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p := items.Pilot{Workspace: "workspace", Ref: items.GitHubRef("team/api", 4), Active: true, Remaining: 5}
	err = dispatchPilot(store, p, []string{"ci:abc"}, func() error { return errors.New("lost reply") })
	if err == nil {
		t.Fatal("expected uncertain delivery")
	}
	recovered, err := items.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	saved, ok := recovered.Pilot(p.Workspace, p.Ref)
	if !ok || saved.Active || saved.Remaining != 4 {
		t.Fatal(saved)
	}
	if err := dispatchPilot(recovered, saved, []string{"ci:abc"}, func() error { t.Fatal("retried ambiguous delivery"); return nil }); err != nil {
		t.Fatal(err)
	}
}

func TestPilotReviewerRequestWaitsForReadyAndRunsOnce(t *testing.T) {
	p := items.Pilot{Reviewers: []string{"org/team", "alice"}}
	pr := items.Item{PR: &items.PullRequest{Draft: true}}
	if keys, _ := pilotTask(p, pr, nil); len(keys) != 0 {
		t.Fatal(keys)
	}
	pr.PR.Draft = false
	keys, tasks := pilotTask(p, pr, nil)
	if len(keys) != 1 || keys[0] != "reviewers" || len(tasks) != 1 || !strings.Contains(tasks[0], "org/team, alice") {
		t.Fatal(keys, tasks)
	}
	p.Seen = keys
	if keys, _ := pilotTask(p, pr, nil); len(keys) != 0 {
		t.Fatal("duplicate reviewer request", keys)
	}
}
