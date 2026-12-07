package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	workitems "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

const (
	oldHead = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	newHead = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func pullRequestSnapshot(head, checks string, runs ...workitems.Check) workitems.Item {
	return workitems.Item{Ref: workitems.Ref{Provider: "github", Key: "acme/platform#1121"}, Kind: workitems.KindPullRequest, Title: "Bounded stop",
		URL: "https://github.com/acme/platform/pull/1121", Repository: "acme/platform", Number: 1121, State: "review", RawState: "open",
		PR: &workitems.PullRequest{Head: "fix/stop", Base: "main", HeadSHA: head, Checks: checks, CheckRuns: runs}}
}

// An agent pushed a new commit and waits for its checks. The wait must not
// settle on the previous head's green checks (what `gh pr checks --watch`
// can do right after a push), nor while the new head has no checks yet; it
// ends when the new head's checks end, with the failing ones and exit 1.
func TestItemsWaitSettlesOnTheNamedCommitOnly(t *testing.T) {
	r := newTestRunner(t)
	_, native := r.open("agent")
	env := map[string]string{}
	for _, entry := range native.Open.Env {
		if name, value, ok := strings.Cut(entry, "="); ok && strings.HasPrefix(name, "LAZYBOX_V2_") {
			env[name] = value
		}
	}
	source := r.bench.Collections.Repositories()[0].Path
	if raw, err := exec.Command("git", "-C", source, "remote", "add", "origin", "https://github.com/acme/platform.git").CombinedOutput(); err != nil {
		t.Fatalf("git remote add: %v %s", err, raw)
	}
	if out := r.cli(env, "", "link", "https://github.com/acme/platform/pull/1121"); out.code != 0 {
		t.Fatalf("link: %+v", out)
	}
	store := r.bench.WorkItems()
	observe := func(item workitems.Item) {
		t.Helper()
		if _, err := store.Observe(item, "", time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	observe(pullRequestSnapshot(oldHead, "success", workitems.Check{Name: "test", Conclusion: "success"}))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stdout := &syncBuffer{}
	done := make(chan result, 1)
	go func() {
		done <- runPowerTo(ctx, t, r.home, env, "", stdout, "items", "wait", "#1121", "--head", newHead[:12], "--timeout", "15s")
	}()
	// The wait has read the pull request once (it asks with focus) while
	// GitHub still shows the old, green head.
	until(t, "the wait reads the tracked pull request", func() bool {
		every, _ := r.bench.ItemTrackingStatus("")
		return every == workitems.OpenFocused
	})
	steps := []workitems.Item{
		pullRequestSnapshot(newHead, "none"),
		pullRequestSnapshot(newHead, "pending", workitems.Check{Name: "test", Status: "in_progress"}),
	}
	for _, step := range steps {
		select {
		case out := <-done:
			t.Fatalf("settled before the new head's checks ended: %+v", out)
		default:
		}
		observe(step)
	}
	observe(pullRequestSnapshot(newHead, "failure",
		workitems.Check{Name: "test", Conclusion: "failure", URL: "https://github.com/acme/platform/actions/runs/1/job/2"},
		workitems.Check{Name: "lint", Conclusion: "success"}))
	out := <-done
	if out.code != exitFailure || !strings.Contains(out.stdout, "acme/platform#1121 bbbbbbb: checks failed (1 of 2)") || !strings.Contains(out.stdout, "✕ test https://github.com/acme/platform/actions/runs/1/job/2") {
		t.Fatalf("failed checks on the new head: %+v", out)
	}

	// Green on the new head: exit 0, and --json says so.
	observe(pullRequestSnapshot(newHead, "success", workitems.Check{Name: "test", Conclusion: "success"}))
	out = r.cli(env, "", "items", "wait", "--json", "--head", newHead, "--timeout", "5s")
	if out.code != 0 || !strings.Contains(out.stdout, `"reached": true`) || !strings.Contains(out.stdout, `"checks": "success"`) {
		t.Fatalf("passed checks: %+v", out)
	}
	// A commit GitHub never shows times out (exit 5) and says why.
	out = r.cli(env, "", "items", "wait", "1121", "--head", "ccccccc", "--timeout", "200ms")
	if out.code != exitTimeout || !strings.Contains(out.err.Error(), "still shows head bbbbbbb, not ccccccc") {
		t.Fatalf("unpushed commit: %+v", out)
	}
	// What this workspace does not deliver is not waited for.
	if out = r.cli(env, "", "items", "wait", "acme/platform#9", "--timeout", "1s"); out.code != exitNotFound {
		t.Fatalf("an untracked pull request: %+v", out)
	}
}

func TestItemsWaitReadsPullRequestNames(t *testing.T) {
	for in, want := range map[string][2]string{
		"310":               {"", "310"},
		"#310":              {"", "310"},
		"acme/platform#310": {"acme/platform#310", ""},
		"https://github.com/acme/platform/pull/310": {"acme/platform#310", ""},
		"github.com/acme/platform/pull/310/checks":  {"acme/platform#310", ""},
		"acme#310": {"", ""},
		"#x":       {"", ""},
		"":         {"", ""},
	} {
		if key, number := pullRequestKey(in); key != want[0] || number != want[1] {
			t.Errorf("%q: %q %q, want %q", in, key, number, want)
		}
	}
	open := func(key string) *pb.ItemLink {
		return &pb.ItemLink{Role: workitems.RoleDelivers, Item: &pb.Item{Kind: workitems.KindPullRequest, Ref: &pb.ItemRef{Key: key}, State: &pb.ItemState{Category: "review"}}}
	}
	two := []*pb.ItemLink{open("acme/api#310"), open("acme/web#310")}
	if _, err := pickPullRequest(two, ""); exitCode(err) != exitUsage || !strings.Contains(err.Error(), "acme/api#310, acme/web#310") {
		t.Fatalf("two open pull requests and none named: %v", err)
	}
	if _, err := pickPullRequest(two, "310"); exitCode(err) != exitUsage {
		t.Fatalf("one number in two repositories: %v", err)
	}
	if l, err := pickPullRequest(two, "acme/web#310"); err != nil || l.Item.Ref.Key != "acme/web#310" {
		t.Fatalf("named: %v %v", l, err)
	}
	if l, err := pickPullRequest(two[:1], ""); err != nil || l.Item.Ref.Key != "acme/api#310" {
		t.Fatalf("the only open one: %v %v", l, err)
	}
}

func TestItemsWaitSettlesOnlyOnAnEnd(t *testing.T) {
	item := func(state, head, checks string) *pb.Item {
		return &pb.Item{Ref: &pb.ItemRef{Key: "acme/api#1"}, State: &pb.ItemState{Category: state}, PullRequest: &pb.ItemPullRequest{HeadSha: head, Checks: checks}}
	}
	for _, c := range []struct {
		item          *pb.Item
		done, reached bool
	}{
		{item("review", oldHead, "success"), false, false},
		{item("review", newHead, "none"), false, false},
		{item("review", newHead, ""), false, false},
		{item("review", newHead, "pending"), false, false},
		{item("review", newHead, "success"), true, true},
		{item("review", newHead, "failure"), true, false},
		{item("review", newHead, "incomplete"), true, false},
		{item("merged", oldHead, "pending"), true, true},
		{item("closed", oldHead, "pending"), true, false},
		{&pb.Item{Ref: &pb.ItemRef{Key: "acme/api#1"}}, false, false},
	} {
		out, done := settled(c.item, newHead[:7])
		if done != c.done || out.Reached != c.reached {
			t.Errorf("%v: done %v reached %v", c.item, done, out.Reached)
		}
	}
}
