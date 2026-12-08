package transport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/availability"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// saveReviewer sets the default reviewer setting and returns what the Runner kept.
func saveReviewer(t *testing.T, f *reviewFixture, mode, reviewer, model string) *pb.ReviewSettings {
	t.Helper()
	settings, err := f.client.GetRunnerSettings(f.owner, &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	settings.Review.ReviewerMode, settings.Review.Reviewer, settings.Review.ReviewerModel = mode, reviewer, model
	if settings, err = f.client.SaveRunnerSettings(f.owner, settings); err != nil {
		t.Fatal(err)
	}
	return settings.Review
}

// briefOf waits for the brief the reviewer's agent received.
func briefOf(t *testing.T, applied chan agent.Operation) agent.Operation {
	t.Helper()
	select {
	case op := <-applied:
		return op
	case <-timeout(t).Done():
		t.Fatal("the brief never reached the reviewer")
	}
	return agent.Operation{}
}

// The default reviewer is a setting of the Runner's: the other agent by
// default (an older setting without a mode keeps meaning what it meant),
// the author's own agent, or a fixed one with its model. A stale reviewer is
// not kept for a mode that names none, and nonsense is refused.
func TestReviewerSettingIsKept(t *testing.T) {
	f := newReviewFixture(t)
	settings, err := f.client.GetRunnerSettings(f.owner, &pb.InfoRequest{})
	if err != nil || settings.Review.ReviewerMode != "other" || settings.Review.Reviewer != "" {
		t.Fatalf("the default is the other agent: %+v %v", settings.GetReview(), err)
	}
	if kept := saveReviewer(t, f, "fixed", "codex-default", "gpt-5.2"); kept.ReviewerMode != "fixed" || kept.Reviewer != "codex-default" || kept.ReviewerModel != "gpt-5.2" {
		t.Fatalf("fixed: %+v", kept)
	}
	if kept := saveReviewer(t, f, "same", "codex-default", "gpt-5.2"); kept.ReviewerMode != "same" || kept.Reviewer != "" || kept.ReviewerModel != "" {
		t.Fatalf("same keeps no reviewer: %+v", kept)
	}
	// A client from before the mode: a reviewer named is a fixed one.
	if kept := saveReviewer(t, f, "", "codex-default", ""); kept.ReviewerMode != "fixed" || kept.Reviewer != "codex-default" {
		t.Fatalf("an older client's reviewer: %+v", kept)
	}
	for _, bad := range [][2]string{{"sometimes", ""}, {"fixed", ""}} {
		settings, _ := f.client.GetRunnerSettings(f.owner, &pb.InfoRequest{})
		settings.Review.ReviewerMode, settings.Review.Reviewer = bad[0], bad[1]
		if _, err := f.client.SaveRunnerSettings(f.owner, settings); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

// StartReview with no reviewer named follows the setting: the other agent
// (Codex reviews Claude's work), the same agent in a fresh conversation, or
// the fixed subscription on its model; the person's focus reaches the brief.
func TestStartReviewUsesTheConfiguredReviewer(t *testing.T) {
	f := newReviewFixture(t)
	request := &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, Focus: "the error path of Handle", RequestKey: "review-request"}
	started, err := f.client.StartReview(f.owner, request)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := f.client.StartReview(f.owner, request)
	if err != nil || replay.GetRun().GetId() != started.Run.Id || replay.GetSession().GetId() != started.Session.Id {
		t.Fatalf("replaying a review start created different work: %v %v", replay, err)
	}
	if started.Run.ReviewerProvider != "codex" || started.Run.Fallback != "" || started.Run.Focus != "the error path of Handle" || started.Session.Title != "Review · Changes · Codex" {
		t.Fatalf("the other agent reviews: %+v", started.Run)
	}
	if brief := briefOf(t, f.codex.Session.Applied); !strings.Contains(brief.Text, "## What the person asked you to focus on\n\n> the error path of Handle") {
		t.Fatalf("the focus is in the brief:\n%s", brief.Text)
	}

	if _, err = f.client.CancelReview(f.owner, &pb.CancelReviewRequest{CollectionId: f.mine.Id, ReviewId: started.Run.Id}); err != nil {
		t.Fatal(err)
	}
	saveReviewer(t, f, "same", "", "")
	same, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID})
	if err != nil {
		t.Fatal(err)
	}
	if same.Run.ReviewerProvider != "claude" || same.Session.Id == f.conversation.ID || same.Run.Fallback != "" || same.Session.Permission != "read-only" {
		t.Fatalf("the same agent, a fresh conversation: %+v %+v", same.Run, same.Session)
	}
	briefOf(t, f.claude.Session.Applied)

	if _, err = f.client.CancelReview(f.owner, &pb.CancelReviewRequest{CollectionId: f.mine.Id, ReviewId: same.Run.Id}); err != nil {
		t.Fatal(err)
	}
	saveReviewer(t, f, "fixed", "codex-default", "gpt-5.2-codex")
	fixed, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID})
	if err != nil {
		t.Fatal(err)
	}
	if fixed.Run.ReviewerProfileId != "codex-default" || f.codex.Session.Open.Model != "gpt-5.2-codex" || f.codex.Session.Open.Permission != "read-only" {
		t.Fatalf("the fixed reviewer on its model: %+v (opened with %+v)", fixed.Run, f.codex.Session.Open)
	}
	briefOf(t, f.codex.Session.Applied)
	if _, err = f.client.CancelReview(f.owner, &pb.CancelReviewRequest{CollectionId: f.mine.Id, ReviewId: fixed.Run.Id}); err != nil {
		t.Fatal(err)
	}
	// A reviewer named for one run (the chevron, `/review claude`) outranks the setting.
	named, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, Provider: "claude"})
	if err != nil || named.Run.ReviewerProvider != "claude" {
		t.Fatalf("a named reviewer: %+v %v", named.GetRun(), err)
	}
	if _, err = f.client.CancelReview(f.owner, &pb.CancelReviewRequest{CollectionId: f.mine.Id, ReviewId: named.Run.Id}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, Focus: strings.Repeat("x", 33<<10)}); err == nil {
		t.Fatal("a focus over 32 KiB was accepted")
	}
}

// The other agent is not installed: the author's own agent reviews, in a
// fresh conversation, and the review says so in its first line.
func TestStartReviewFallsBackWhenTheOtherAgentIsNotAvailable(t *testing.T) {
	f := newReviewFixture(t)
	worker := filepath.Join(t.TempDir(), "worker.mjs")
	if err := os.WriteFile(worker, []byte("//"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.bench.Availability = &availability.Cache{Probe: availability.Probe{ClaudeBinary: "/bin/sh", Worker: worker, Node: "/bin/sh",
		LookPath: func(name string) (string, error) {
			if name == "codex" {
				return "", errors.New("not found")
			}
			return "/fixture/" + name, nil
		},
		Version: func(context.Context, string) (string, error) { return "1.0.0", nil },
	}}
	f.bench.Availability.Programs(timeout(t), false)
	started, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID})
	if err != nil {
		t.Fatal(err)
	}
	if started.Run.ReviewerProvider != "claude" || started.Session.Id == f.conversation.ID || started.Run.Fallback != "Codex is not available, so a fresh Claude conversation reviews." || !strings.HasSuffix(started.Run.Detail, started.Run.Fallback) {
		t.Fatalf("fallback: %+v", started.Run)
	}
	briefOf(t, f.claude.Session.Applied)
	if _, err = f.client.CancelReview(f.owner, &pb.CancelReviewRequest{CollectionId: f.mine.Id, ReviewId: started.Run.Id}); err != nil {
		t.Fatal(err)
	}
	// Asked for by name, an agent that is not available is refused, not replaced.
	if _, err = f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, Provider: "codex"}); err == nil || !strings.Contains(err.Error(), "Codex is not available") {
		t.Fatalf("a named reviewer that is not available: %v", err)
	}
}

// Codex is installed but its only subscription needs a new sign-in: the
// same fallback.
func TestStartReviewFallsBackWhenTheOtherAgentIsSignedOut(t *testing.T) {
	f := newReviewFixture(t)
	if err := f.bench.Accounts.Observe("codex-default", agent.AccountObservation{State: "auth_required"}); err != nil {
		t.Fatal(err)
	}
	started, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID})
	if err != nil {
		t.Fatal(err)
	}
	if started.Run.ReviewerProvider != "claude" || started.Run.Fallback != "Codex is not available, so a fresh Claude conversation reviews." {
		t.Fatalf("fallback: %+v", started.Run)
	}
}

// Codex's only subscription is out of capacity. A review does not open a
// Codex conversation that would fail at its first turn: the default gives
// way and says why, and Codex asked for by name (the agent, or that
// subscription) is refused before anything is opened. Once the limit's reset
// has passed, Codex reviews again.
func TestStartReviewDoesNotUseASubscriptionAtItsLimit(t *testing.T) {
	f := newReviewFixture(t)
	later := time.Now().Add(3 * time.Hour).Unix()
	if err := f.bench.Accounts.Observe("codex-default", agent.AccountObservation{State: "exhausted", ResetAt: later}); err != nil {
		t.Fatal(err)
	}
	conversations := func() int { return len(f.bench.List()) }
	before := conversations()
	for _, named := range []*pb.StartReviewRequest{
		{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, Provider: "codex"},
		{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, ProfileId: "codex-default"},
	} {
		if _, err := f.client.StartReview(f.owner, named); err == nil || !strings.Contains(err.Error(), "cannot review now") || !strings.Contains(err.Error(), "reached its limit") {
			t.Fatalf("a named reviewer at its limit: %v", err)
		}
	}
	if after := conversations(); after != before {
		t.Fatalf("a refused review opened a conversation: %d, then %d", before, after)
	}
	started, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID})
	if err != nil {
		t.Fatal(err)
	}
	if started.Run.ReviewerProvider != "claude" || started.Run.Fallback != "Codex reached its limit, so a fresh Claude conversation reviews." {
		t.Fatalf("fallback: %+v", started.Run)
	}
	briefOf(t, f.claude.Session.Applied)
	if _, err = f.client.CancelReview(f.owner, &pb.CancelReviewRequest{CollectionId: f.mine.Id, ReviewId: started.Run.Id}); err != nil {
		t.Fatal(err)
	}
	// The reset passed: the next use tells, so Codex is asked.
	if err := f.bench.Accounts.Observe("codex-default", agent.AccountObservation{State: "exhausted", ResetAt: time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}
	again, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, Provider: "codex"})
	if err != nil || again.Run.ReviewerProvider != "codex" || again.Run.Fallback != "" {
		t.Fatalf("after the reset: %+v %v", again.GetRun(), err)
	}
	if _, err = f.client.CancelReview(f.owner, &pb.CancelReviewRequest{CollectionId: f.mine.Id, ReviewId: again.Run.Id}); err != nil {
		t.Fatal(err)
	}
	// A usage window that is full counts, whatever the account's state says.
	if err := f.bench.Accounts.Observe("codex-default", agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{{Name: "weekly", UsedPercent: 100, ResetAt: later}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, Provider: "codex"}); err == nil || !strings.Contains(err.Error(), "reached its limit") {
		t.Fatalf("a full usage window: %v", err)
	}
}

// Claude's Fable limit is full while its account serves other models. A
// reviewer fixed to Fable gives way and says why, and Fable asked for by name
// is refused before anything is opened; the same subscription still reviews
// on another model, and on Fable again once that limit resets.
func TestStartReviewDoesNotUseAModelAtItsOwnLimit(t *testing.T) {
	f := newReviewFixture(t)
	const fable = "claude-fable-5-2"
	later := time.Now().Add(3 * time.Hour).Unix()
	if err := f.bench.Accounts.Observe("claude-default", agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{{Name: agent.FableWindow, UsedPercent: 100, ResetAt: later}, {Name: "five_hour", UsedPercent: 20}}}); err != nil {
		t.Fatal(err)
	}
	cancel := func(run *pb.ReviewRun) {
		t.Helper()
		if _, err := f.client.CancelReview(f.owner, &pb.CancelReviewRequest{CollectionId: f.mine.Id, ReviewId: run.Id}); err != nil {
			t.Fatal(err)
		}
	}
	saveReviewer(t, f, "fixed", "claude-default", fable)
	started, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID})
	if err != nil {
		t.Fatal(err)
	}
	if started.Run.ReviewerProvider != "codex" || !strings.HasPrefix(started.Run.Fallback, "Claude") || !strings.HasSuffix(started.Run.Fallback, " reached its limit for the model you chose, so Codex reviews.") {
		t.Fatalf("a fixed reviewer whose model is at its limit: %+v", started.Run)
	}
	briefOf(t, f.codex.Session.Applied)
	cancel(started.Run)

	before := len(f.bench.List())
	for _, named := range []*pb.StartReviewRequest{
		{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, ProfileId: "claude-default", Model: fable},
		{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID, Provider: "claude", Model: fable},
	} {
		if _, err := f.client.StartReview(f.owner, named); err == nil || !strings.Contains(err.Error(), "cannot review now: it reached its limit for the model you chose") {
			t.Fatalf("a named reviewer on a model at its limit: %v", err)
		}
	}
	if after := len(f.bench.List()); after != before {
		t.Fatalf("a refused review opened a conversation: %d, then %d", before, after)
	}

	saveReviewer(t, f, "fixed", "claude-default", "claude-opus-5-5")
	other, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID})
	if err != nil || other.Run.ReviewerProfileId != "claude-default" || other.Run.Fallback != "" || f.claude.Session.Open.Model != "claude-opus-5-5" {
		t.Fatalf("another model of the same subscription: %+v %v", other.GetRun(), err)
	}
	cancel(other.Run)

	if err := f.bench.Accounts.Observe("claude-default", agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{{Name: agent.FableWindow, UsedPercent: 100, ResetAt: time.Now().Add(-time.Minute).Unix()}}}); err != nil {
		t.Fatal(err)
	}
	saveReviewer(t, f, "fixed", "claude-default", fable)
	again, err := f.client.StartReview(f.owner, &pb.StartReviewRequest{CollectionId: f.mine.Id, SourceSessionId: f.conversation.ID})
	if err != nil || again.Run.ReviewerProfileId != "claude-default" || again.Run.Fallback != "" || f.claude.Session.Open.Model != fable {
		t.Fatalf("after the Fable limit reset: %+v %v", again.GetRun(), err)
	}
	cancel(again.Run)
}

// With two Codex subscriptions, the one at its limit is passed over for the
// one that can work, whoever asked: the agent by name, or a setting that
// fixes the limited one. Each reason a reviewer cannot work is named as it
// is, an agent whose program is missing is not blamed on its subscriptions,
// and with nobody left the review is refused with the reason.
func TestStartReviewPicksASubscriptionThatCanWorkAndSaysWhyNoneCan(t *testing.T) {
	f := newReviewFixture(t)
	spare := accounts.Profile{ID: "spare", Provider: "codex", Label: "Spare", Isolation: "environment", Home: filepath.Join(f.bench.Config.State, "accounts", "spare", "codex")}
	if err := accounts.StoreProfile(f.bench.Config.State, spare); err != nil {
		t.Fatal(err)
	}
	if err := f.bench.ReloadProfiles(); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(3 * time.Hour).Unix()
	observe := func(id string, o agent.AccountObservation) {
		t.Helper()
		if err := f.bench.Accounts.Observe(id, o); err != nil {
			t.Fatal(err)
		}
	}
	review := func(req *pb.StartReviewRequest) *pb.ReviewRun {
		t.Helper()
		req.CollectionId, req.SourceSessionId = f.mine.Id, f.conversation.ID
		started, err := f.client.StartReview(f.owner, req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.client.CancelReview(f.owner, &pb.CancelReviewRequest{CollectionId: f.mine.Id, ReviewId: started.Run.Id}); err != nil {
			t.Fatal(err)
		}
		return started.Run
	}
	refused := func(req *pb.StartReviewRequest, want string) {
		t.Helper()
		req.CollectionId, req.SourceSessionId = f.mine.Id, f.conversation.ID
		if _, err := f.client.StartReview(f.owner, req); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want a refusal with %q: %v", want, err)
		}
	}
	observe("codex-default", agent.AccountObservation{State: "exhausted", ResetAt: later})
	if run := review(&pb.StartReviewRequest{Provider: "codex"}); run.ReviewerProfileId != "spare" {
		t.Fatalf("Codex by name used %q, not the subscription that can work", run.ReviewerProfileId)
	}
	if run := review(&pb.StartReviewRequest{}); run.ReviewerProfileId != "spare" || run.Fallback != "" {
		t.Fatalf("the default reviewer: %q %q", run.ReviewerProfileId, run.Fallback)
	}
	saveReviewer(t, f, "fixed", "codex-default", "")
	if run := review(&pb.StartReviewRequest{}); run.ReviewerProfileId != "spare" || run.Fallback != "Codex reached its limit, so Codex reviews." {
		t.Fatalf("a fixed subscription at its limit: %q %q", run.ReviewerProfileId, run.Fallback)
	}
	// A fixed agent, none of whose subscriptions can work: a rate limit is called one.
	saveReviewer(t, f, "fixed", "codex", "")
	observe("spare", agent.AccountObservation{State: "throttled", ResetAt: later})
	observe("codex-default", agent.AccountObservation{State: "throttled", ResetAt: later})
	refused(&pb.StartReviewRequest{Provider: "codex"}, "Codex cannot review now: it is rate limited")
	if run := review(&pb.StartReviewRequest{}); run.ReviewerProvider != "claude" || run.Fallback != "Codex is rate limited, so a fresh Claude conversation reviews." {
		t.Fatalf("a fixed agent that is rate limited: %q %q", run.ReviewerProvider, run.Fallback)
	}
	saveReviewer(t, f, "other", "", "")
	// The most hopeful subscription sums the agent up: a limit passes, a billing problem does not.
	observe("spare", agent.AccountObservation{State: "billing_error"})
	refused(&pb.StartReviewRequest{Provider: "codex"}, "it is rate limited")
	observe("codex-default", agent.AccountObservation{State: "billing_error"})
	if run := review(&pb.StartReviewRequest{}); run.Fallback != "Codex has a billing problem, so a fresh Claude conversation reviews." {
		t.Fatalf("a billing problem: %q", run.Fallback)
	}
	refused(&pb.StartReviewRequest{ProfileId: "spare"}, "Codex · Spare cannot review now: it has a billing problem")
	// Nobody is left.
	observe("claude-default", agent.AccountObservation{State: "exhausted", ResetAt: later})
	refused(&pb.StartReviewRequest{}, "no agent can review now: Codex has a billing problem")
	// A missing program is the reason, whatever its subscriptions say.
	worker := filepath.Join(t.TempDir(), "worker.mjs")
	if err := os.WriteFile(worker, []byte("//"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.bench.Availability = &availability.Cache{Probe: availability.Probe{ClaudeBinary: "/bin/sh", Worker: worker, Node: "/bin/sh",
		LookPath: func(name string) (string, error) {
			if name == "codex" {
				return "", errors.New("not found")
			}
			return "/fixture/" + name, nil
		},
		Version: func(context.Context, string) (string, error) { return "1.0.0", nil },
	}}
	f.bench.Availability.Programs(timeout(t), false)
	refused(&pb.StartReviewRequest{Provider: "codex"}, "Codex is not available on this Runner")
}
