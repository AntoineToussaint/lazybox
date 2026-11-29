package transport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// codexAndClaude registers one isolated codex subscription ("a") on b, beside
// the local claude-default and codex-default accounts every Runner has, each
// agent with its own fixture adapter.
func codexAndClaude(t *testing.T, b *runner.Bench) (codex, claude rotatingFixture) {
	t.Helper()
	root := filepath.Join(b.Config.State, "accounts")
	for _, p := range []accounts.Profile{
		{ID: "a", Provider: "codex", Isolation: "environment", Home: filepath.Join(root, "a", "codex")},
	} {
		if err := accounts.StoreProfile(b.Config.State, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.ReloadProfiles(); err != nil {
		t.Fatal(err)
	}
	codex, claude = rotatingFixture{opened: make(chan *rotatingNative, 4)}, rotatingFixture{opened: make(chan *rotatingNative, 4)}
	b.Adapters["codex"], b.Adapters["claude"] = codex, claude
	return codex, claude
}

// oneTurn has the person ask, and the agent answer, on n.
func oneTurn(t *testing.T, service *Service, id string, n *rotatingNative, ask, answer string) {
	t.Helper()
	if _, err := service.Apply(context.Background(), &pb.ApplyRequest{SessionId: id, OperationId: "ask-" + ask, Operation: &pb.ApplyRequest_Message{Message: &pb.Message{Text: ask}}}); err != nil {
		t.Fatal(err)
	}
	delivered(t, n)
	n.Events <- agent.Event{Type: "turn_started"}
	n.Events <- agent.Event{Type: "message_delta", Text: answer}
	n.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
}

func opened(t *testing.T, f rotatingFixture) *rotatingNative {
	t.Helper()
	select {
	case n := <-f.opened:
		return n
	case <-time.After(5 * time.Second):
		t.Fatal("no conversation opened")
	}
	return nil
}

// The person continues a Codex conversation with Claude: a new conversation
// in the same place, whose first message is a Lazybox continuation brief
// (what was asked and answered, how to read the work's state, the Runner's
// evidence) linked to the source; both conversations keep the link, and a
// retry returns the same conversation.
func TestContinueElsewhereOpensALinkedConversationWithABrief(t *testing.T) {
	service, _ := collectionService(t)
	b := service.Bench
	codex, claude := codexAndClaude(t, b)
	ctx := context.Background()
	cwd := t.TempDir()
	source, err := service.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "a", Cwd: cwd, Options: &pb.RunnerOptions{Permission: "read-only"}})
	if err != nil {
		t.Fatal(err)
	}
	id := source.Session.Id
	first := opened(t, codex)
	oneTurn(t, service, id, first, "Fix the flaky login test", "Patched auth.ts; the retry test still fails.")
	e, _ := b.Get(id)
	until(t, "turn not ended", func() bool { return !e.Engine.Snapshot().Busy })

	if _, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: id, ProfileId: "claude-default"}); err == nil {
		t.Fatal("continued without a request key")
	}
	if _, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: id, ProfileId: "missing", RequestKey: "k"}); err == nil {
		t.Fatal("continued on a subscription that is not signed in")
	}
	got, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: id, ProfileId: "claude-default", RequestKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	next := opened(t, claude)
	if got.Warning != "" || got.Session.ContinuedFromSessionId != id || got.Session.WorkingDirectory != cwd || got.Session.Permission != "read-only" || next.Open.Profile != "claude-default" {
		t.Fatalf("not a linked conversation in the same place: %+v", got)
	}
	brief := delivered(t, next)
	for _, want := range []string{"Fix the flaky login test", "Patched auth.ts", "git status", "The person moved the work to you", "Where the work stands", cwd} {
		if !strings.Contains(brief.Text, want) {
			t.Fatalf("brief lacks %q:\n%s", want, brief.Text)
		}
	}
	if brief.Origin == nil || brief.Origin.Kind != agent.OriginContinuation || brief.Origin.Session != id || brief.Origin.From != "Codex" {
		t.Fatalf("the brief is not a Lazybox continuation linked to its source: %+v", brief.Origin)
	}
	view, err := service.GetSession(ctx, &pb.SessionRequest{SessionId: id})
	if err != nil || view.Session.ContinuedInSessionId != got.Session.Id {
		t.Fatalf("the source does not link to its continuation: %+v %v", view, err)
	}
	// A retry is the same conversation: nothing opens, nothing is sent again.
	again, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: id, ProfileId: "claude-default", RequestKey: "k1"})
	if err != nil || again.Session.Id != got.Session.Id || len(claude.opened) != 0 || len(next.Applied) != 0 {
		t.Fatalf("a retry opened or sent again: %+v %v", again, err)
	}
	// The link is on disk: a record read back keeps both ends.
	saved, err := b.History.Get(ctx, got.Session.Id)
	if err != nil || saved.ContinuedFrom != id || saved.ContinuationKey != "k1" {
		t.Fatalf("%+v %v", saved, err)
	}
	if saved, err = b.History.Get(ctx, id); err != nil || saved.ContinuedIn != got.Session.Id {
		t.Fatalf("%+v %v", saved, err)
	}
}

// policyContinuesIn installs the bundled Subscription rotation extension with
// continueIn set, and approves it.
func policyContinuesIn(t *testing.T, b *runner.Bench, agents string) {
	t.Helper()
	snap, err := b.Extensions().InstallExample("subscription-rotation")
	if err != nil {
		t.Fatal(err)
	}
	info, _ := snap.Find("subscription-rotation")
	manifest := filepath.Join(b.Extensions().Dir(), info.ID, "extension.yaml")
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(manifest, append(data, []byte("\n  continueIn: ["+agents+"]\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, _ = b.Extensions().Reload()
	info, _ = snap.Find("subscription-rotation")
	if strings.Join(info.Manifest.AccountPolicy.ContinueIn, ",") != agents {
		t.Fatalf("continueIn not read: %+v", info.Manifest.AccountPolicy)
	}
	if _, err = b.Extensions().Approve(info.ID, info.Manifest.Grants, info.Manifest.Hosts); err != nil {
		t.Fatal(err)
	}
}

// With an account policy that continues Codex conversations in Claude, a
// Codex conversation whose only subscription is used up continues by itself
// in a new Claude conversation, once, with a brief the Runner writes from its
// journal. A rate limit does not move it.
func TestAccountPolicyContinuesInAnotherAgentWhenNoSubscriptionIsLeft(t *testing.T) {
	service, _ := collectionService(t)
	b := service.Bench
	codex, claude := codexAndClaude(t, b)
	ctx := context.Background()
	start := func() (string, *rotatingNative) {
		t.Helper()
		r, err := service.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "a", Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		n := opened(t, codex)
		oneTurn(t, service, r.Session.Id, n, "Migrate the billing tables", "Wrote the migration; tests pending.")
		return r.Session.Id, n
	}
	limit := func(n *rotatingNative, state string) {
		n.Events <- agent.Event{Type: "turn_started"}
		n.Events <- agent.Event{Type: "failure", Status: state, Account: &agent.AccountObservation{State: state, ResetAt: time.Now().Add(time.Hour).Unix()}}
		n.Events <- agent.Event{Type: "turn_ended", Status: "failed"}
	}
	quiet := func(what string) {
		t.Helper()
		select {
		case <-claude.opened:
			t.Fatal(what)
		case <-time.After(300 * time.Millisecond):
		}
	}

	// The local Codex sign-in is used up too: no Codex account can take work.
	if err := b.Accounts.Observe("codex-default", agent.AccountObservation{State: "exhausted", ResetAt: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	// No policy: the conversation waits for the person.
	id, n := start()
	limit(n, "exhausted")
	quiet("continued without an account policy")

	policyContinuesIn(t, b, "claude")
	// A rate limit passes in minutes: it waits.
	id, n = start()
	limit(n, "throttled")
	quiet("a rate limit moved the conversation")

	id, n = start()
	limit(n, "exhausted")
	next := opened(t, claude)
	brief := delivered(t, next)
	for _, want := range []string{"Migrate the billing tables", "Wrote the migration", "reached its limit", "automatically", "git status", "Where the work stands"} {
		if !strings.Contains(brief.Text, want) {
			t.Fatalf("brief lacks %q:\n%s", want, brief.Text)
		}
	}
	if brief.Origin == nil || brief.Origin.Kind != agent.OriginContinuation || brief.Origin.Session != id || !strings.Contains(brief.Origin.Detail, "automatically") {
		t.Fatalf("%+v", brief.Origin)
	}
	view, err := service.GetSession(ctx, &pb.SessionRequest{SessionId: id})
	if err != nil || view.Session.ContinuedInSessionId != next.Open.ID {
		t.Fatalf("the source does not link to its continuation: %+v %v", view, err)
	}
	// Once: another turn ending at the limit continues nothing more.
	limit(n, "exhausted")
	quiet("continued twice")
}
