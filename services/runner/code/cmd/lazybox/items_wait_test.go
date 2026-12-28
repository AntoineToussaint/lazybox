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

// tracked is a Runner whose workspace delivers acme/platform#1121, the
// environment of an agent in it, and how a test says what GitHub shows.
func tracked(t *testing.T) (*testRunner, map[string]string, func(workitems.Item)) {
	t.Helper()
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
	return r, env, func(item workitems.Item) {
		t.Helper()
		if _, err := store.Observe(item, "", time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
}

// waitInBackground runs `lazybox items wait` and returns once it has read the
// pull request at least once (it asks with focus).
func waitInBackground(t *testing.T, r *testRunner, env map[string]string, args ...string) chan result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	done := make(chan result, 1)
	go func() {
		done <- runPowerTo(ctx, t, r.home, env, "", &syncBuffer{}, append([]string{"items", "wait"}, args...)...)
	}()
	until(t, "the wait reads the tracked pull request", func() bool {
		every, _ := r.bench.ItemTrackingStatus("")
		return every == workitems.OpenFocused
	})
	return done
}

// An agent pushed a new commit and waits for its checks. The wait must not
// settle on the previous head's green checks (what `gh pr checks --watch`
// can do right after a push), nor while the new head has no checks yet; it
// ends when the new head's checks end, with the failing ones and exit 1.
func TestItemsWaitSettlesOnTheNamedCommitOnly(t *testing.T) {
	r, env, observe := tracked(t)
	observe(pullRequestSnapshot(oldHead, "success", workitems.Check{Name: "test", Conclusion: "success"}))

	done := waitInBackground(t, r, env, "#1121", "--head", newHead[:12], "--timeout", "15s")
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
	// A commit GitHub never shows times out (exit 5) and says why, from a
	// last read after the deadline: here the deadline passes before any read.
	out = r.cli(env, "", "items", "wait", "1121", "--head", "ccccccc", "--timeout", "1ns")
	if out.code != exitTimeout || !strings.Contains(out.err.Error(), "still shows head bbbbbbb, not ccccccc") {
		t.Fatalf("unpushed commit: %+v", out)
	}
	// What this workspace does not deliver is not waited for.
	if out = r.cli(env, "", "items", "wait", "acme/platform#9", "--timeout", "1s"); out.code != exitNotFound {
		t.Fatalf("an untracked pull request: %+v", out)
	}
}

// A wait without a pull request named waits for the only open one, and keeps
// waiting for it: it merging is the end it reports (it stops being "the only
// open one" then), and another opened meanwhile is not the one it waits for.
func TestItemsWaitWithoutANameKeepsThePullRequestItChose(t *testing.T) {
	r, env, observe := tracked(t)
	observe(pullRequestSnapshot(newHead, "pending", workitems.Check{Name: "test", Status: "in_progress"}))
	done := waitInBackground(t, r, env, "--head", newHead, "--timeout", "15s")
	if out := r.cli(env, "", "link", "https://github.com/acme/platform/pull/1122"); out.code != 0 {
		t.Fatalf("link another: %+v", out)
	}
	other := pullRequestSnapshot(oldHead, "success", workitems.Check{Name: "test", Conclusion: "success"})
	other.Ref.Key, other.Number, other.URL = "acme/platform#1122", 1122, "https://github.com/acme/platform/pull/1122"
	observe(other)
	merged := pullRequestSnapshot(newHead, "pending", workitems.Check{Name: "test", Status: "in_progress"})
	merged.State, merged.RawState, merged.ClosedAt = "merged", "merged", time.Now()
	observe(merged)
	out := <-done
	if out.code != 0 || !strings.Contains(out.stdout, "acme/platform#1121 bbbbbbb: merged") {
		t.Fatalf("the chosen pull request merged: %+v", out)
	}
}

// Without --head, the wait is for this checkout's HEAD on the pull request's
// branch, even while GitHub still shows the previous push, green.
func TestItemsWaitDefaultsToTheCheckoutsHead(t *testing.T) {
	r, env, observe := tracked(t)
	checkout := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "fix/stop"}, {"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "pushed"}} {
		if out, err := exec.Command("git", append([]string{"-C", checkout}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	raw, err := exec.Command("git", "-C", checkout, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(string(raw))
	if got := localHead(context.Background(), checkout, "fix/stop"); got != head {
		t.Fatalf("local head on the branch: %q, want %s", got, head)
	}
	if got := localHead(context.Background(), checkout, "main"); got != "" {
		t.Fatalf("on another branch: %q", got)
	}
	if out, err := exec.Command("git", "-C", checkout, "checkout", "--detach").CombinedOutput(); err != nil {
		t.Fatalf("detach: %v %s", err, out)
	}
	if got := localHead(context.Background(), checkout, "fix/stop"); got != "" {
		t.Fatalf("a detached HEAD is on no branch: %q", got)
	}
	if out, err := exec.Command("git", "-C", checkout, "checkout", "fix/stop").CombinedOutput(); err != nil {
		t.Fatalf("checkout: %v %s", err, out)
	}

	t.Chdir(checkout)
	observe(pullRequestSnapshot(oldHead, "success", workitems.Check{Name: "test", Conclusion: "success"}))
	// The deadline passes before any read (as on a loaded machine): the last
	// read after it still says which head GitHub shows.
	out := r.cli(env, "", "items", "wait", "1121", "--timeout", "1ns")
	if out.code != exitTimeout || !strings.Contains(out.err.Error(), "not "+head[:7]) {
		t.Fatalf("settled on the previous push's green checks: %+v", out)
	}
	observe(pullRequestSnapshot(head, "success", workitems.Check{Name: "test", Conclusion: "success"}))
	if out = r.cli(env, "", "items", "wait", "1121", "--timeout", "5s"); out.code != 0 || !strings.Contains(out.stdout, head[:7]+": checks passed") {
		t.Fatalf("the checkout's head passed: %+v", out)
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
		{item("merged", oldHead, "pending"), true, false},
		{item("merged", newHead, "pending"), true, true},
		{item("merged", "", "success"), true, false},
		{item("closed", oldHead, "pending"), true, false},
		{&pb.Item{Ref: &pb.ItemRef{Key: "acme/api#1"}}, false, false},
	} {
		out, done := settled(c.item, newHead[:7])
		if done != c.done || out.Reached != c.reached {
			t.Errorf("%v: done %v reached %v", c.item, done, out.Reached)
		}
	}
}

func TestItemsWaitStopsOnSupersededHead(t *testing.T) {
	r, env, observe := tracked(t)
	observe(pullRequestSnapshot(oldHead, "pending"))
	done := waitInBackground(t, r, env, "--json", "--head", oldHead[:12], "--timeout", "3s")
	observe(pullRequestSnapshot(newHead, "success"))
	out := <-done
	if out.code != exitFailure || !strings.Contains(out.stdout, `"state": "superseded"`) ||
		!strings.Contains(out.stdout, `"currentHead": "`+newHead+`"`) ||
		!strings.Contains(out.stdout, `"reached": false`) || strings.Contains(out.stdout, "success") {
		t.Fatalf("a different commit must never authorize a follow-up: %+v", out)
	}
}

func TestItemsWaitIgnoresPreviousAndTransientHeads(t *testing.T) {
	var p headProgress
	for _, head := range []string{oldHead, oldHead, newHead, "", oldHead, newHead, oldHead} {
		if p.superseded(head, newHead[:10]) {
			t.Fatalf("prematurely ended on %s", head)
		}
	}
	if !p.superseded(oldHead, newHead[:10]) {
		t.Fatal("did not recognize confirmed replacement")
	}
}

func TestPlainCheckWait(t *testing.T) {
	watch := []string{"lazybox", "items", "wait", "407", "--head", newHead}
	if key, head := plainCheckWait(watch); key != "#407" || head != newHead {
		t.Fatal(key, head)
	}
	for _, argv := range [][]string{append(watch, "--merge", "squash"), {"sh", "-c", strings.Join(watch, " ")}, watch[:4]} {
		if key, _ := plainCheckWait(argv); key != "" {
			t.Fatal(argv)
		}
	}
}

func TestItemsWaitImmediatelyAfterLink(t *testing.T) {
	r, env, observe := tracked(t)
	store := r.bench.WorkItems()
	link := store.Links(workitems.Filter{})[0]
	unrelated := workitems.Branch{Workspace: link.Workspace, Member: "other", Repository: "acme/other", Name: "fix/other"}
	if _, err := store.SeeBranch(unrelated); err != nil {
		t.Fatal(err)
	}
	if err := store.CheckedBranch(unrelated, "", context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	if store.Problem(link.Workspace, time.Now()) == "" {
		t.Fatal("missing unrelated branch error")
	}
	// A delivered link exists before its first GitHub read. A short wait
	// must time out, not report a missing link or fail on the other branch.
	out := r.cli(env, "", "items", "wait", "1121", "--head", newHead, "--timeout", "100ms")
	if out.code != exitTimeout {
		t.Fatalf("before first read: %+v", out)
	}
	observe(pullRequestSnapshot(newHead, "success", workitems.Check{Name: "test", Conclusion: "success"}))
	out = r.cli(env, "", "items", "wait", "1121", "--head", newHead)
	if out.code != 0 || strings.Contains(out.stderr, "deadline exceeded") {
		t.Fatalf("observed PR: %+v", out)
	}
}
