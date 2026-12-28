package runner

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
)

func TestTriggerDecision(t *testing.T) {
	p := items.PullRequest{HeadSHA: "a", Head: "branch", Base: "main", Mergeable: true, MergeableState: "clean", Checks: "success"}
	grant := items.Trigger{Action: "merge", Head: "a", Branch: "branch", Base: "main", Active: true}
	item := items.Item{RawState: "open", PR: &p}
	if _, ok := items.TriggerDecision(grant, item); !ok {
		t.Fatal("clean revision")
	}
	for _, change := range []func(*items.PullRequest){
		func(p *items.PullRequest) { p.Checks = "failure" }, func(p *items.PullRequest) { p.Checks = "pending" }, func(p *items.PullRequest) { p.Checks = "incomplete" },
		func(p *items.PullRequest) { p.Draft = true }, func(p *items.PullRequest) { p.HeadSHA = "b" }, func(p *items.PullRequest) { p.Base = "release" }, func(p *items.PullRequest) { p.Head = "other" }, func(p *items.PullRequest) { p.Mergeable = false }, func(p *items.PullRequest) { p.MergeableState = "behind" }, func(p *items.PullRequest) { p.Review = "changes_requested" }, func(p *items.PullRequest) { p.Review = "review_required" },
	} {
		copy := p
		change(&copy)
		item.PR = &copy
		if _, ok := items.TriggerDecision(grant, item); ok {
			t.Fatalf("unsafe merge %+v", copy)
		}
	}
	item.PR = &p
	grant.Action = "fix"
	if _, ok := items.TriggerDecision(grant, item); ok {
		t.Fatal("woke on green")
	}
	p.Checks = "failure"
	if _, ok := items.TriggerDecision(grant, item); !ok {
		t.Fatal("missed failure")
	}
	grant.Action = "merged"
	if s, _ := items.TriggerDecision(grant, item); s != "" {
		t.Fatal("early merge notice")
	}
	item.RawState = "merged"
	if s, ok := items.TriggerDecision(grant, item); s != "Merged" || ok {
		t.Fatal("wrong merge notice")
	}
}

func TestPullTriggerCrashAndCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	store, err := items.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ref := items.GitHubRef("team/api", 5)
	if _, err = store.Link(items.Link{Workspace: "w", Ref: ref, Role: items.RoleDelivers}); err != nil {
		t.Fatal(err)
	}
	item := items.Item{Kind: items.KindPullRequest, Ref: ref, RawState: "open", PR: &items.PullRequest{HeadSHA: "a", Head: "feature", Base: "main", Checks: "failure"}}
	if _, err = store.Observe(item, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	arm := func() {
		if err := store.ChangeTrigger("w", ref, "fix", func(items.LinkView, items.Trigger) (items.Trigger, error) {
			return items.Trigger{Active: true, Head: "a", Branch: "feature", Base: "main"}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	arm()
	store, err = items.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	link := store.Links(items.Filter{})[0]
	grant := link.Triggers[0]
	if !link.Watching() {
		t.Fatal("grant lost on restart")
	}
	status, _ := items.TriggerDecision(grant, item)
	if err = consumeTrigger(store, link, grant, status, func() error { return errors.New("unknown") }); err == nil {
		t.Fatal("missing error")
	}
	store, err = items.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if store.Links(items.Filter{})[0].Watching() {
		t.Fatal("retried after crash")
	}
	arm()
	if err = consumeTrigger(store, link, grant, status, func() error { t.Fatal("stale poll took new grant"); return nil }); err != nil {
		t.Fatal(err)
	}
	if err = store.Unlink("w", ref); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Link(items.Link{Workspace: "w", Ref: ref, Role: items.RoleDelivers}); err != nil {
		t.Fatal(err)
	}
	if store.Links(items.Filter{})[0].Watching() {
		t.Fatal("unlink left grant")
	}
}
