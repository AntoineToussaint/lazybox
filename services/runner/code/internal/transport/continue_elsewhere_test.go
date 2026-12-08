package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/sessionstore"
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

// policyContinuesIn installs the bundled Subscription Management extension
// with continueIn set to agents and a continue:<agent> grant for each, and
// approves it.
func policyContinuesIn(t *testing.T, b *runner.Bench, agents ...string) {
	t.Helper()
	snap, err := b.Extensions().InstallExample("subscription-rotation")
	if err != nil {
		t.Fatal(err)
	}
	info, _ := snap.Find("subscription-rotation")
	grants := "  - switch:codex\n  - switch:claude\n"
	for _, agent := range agents {
		grants += "  - continue:" + agent + "\n"
	}
	manifest := "lazybox: 1\nname: Subscription Management\ngrants:\n" + grants + "accountPolicy:\n  switchOnLimit: true\n  continueIn: [" + strings.Join(agents, ", ") + "]\n"
	if err = os.WriteFile(filepath.Join(b.Extensions().Dir(), info.ID, "extension.yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, _ = b.Extensions().Reload()
	info, _ = snap.Find("subscription-rotation")
	if !slices.Equal(info.Manifest.AccountPolicy.ContinueIn, agents) || len(info.Issues) != 0 {
		t.Fatalf("continueIn not read: %+v %+v", info.Manifest.AccountPolicy, info.Issues)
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

// The account a conversation runs on now decides: one switched from A to B
// stays on Codex while A can take work again, and leaves it once A cannot.
func TestContinueInFollowsTheAccountTheConversationRunsOnNow(t *testing.T) {
	service, _ := collectionService(t)
	b := service.Bench
	codex, claude := codexAndClaude(t, b)
	root := filepath.Join(b.Config.State, "accounts")
	if err := accounts.StoreProfile(b.Config.State, accounts.Profile{ID: "b", Provider: "codex", Isolation: "environment", Home: filepath.Join(root, "b", "codex")}); err != nil {
		t.Fatal(err)
	}
	if err := b.ReloadProfiles(); err != nil {
		t.Fatal(err)
	}
	if err := b.Accounts.Observe("codex-default", agent.AccountObservation{State: "exhausted", ResetAt: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	policyContinuesIn(t, b, "claude")
	ctx := context.Background()
	r, err := service.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "a", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	id := r.Session.Id
	first := opened(t, codex)
	oneTurn(t, service, id, first, "Tidy the CLI flags", "Renamed --verbose.")
	e, _ := b.Get(id)
	until(t, "turn not ended", func() bool { return !e.Engine.Snapshot().Busy })
	if _, err := service.SwitchSubscription(ctx, &pb.SwitchSubscriptionRequest{SessionId: id, ProfileId: "b"}); err != nil {
		t.Fatal(err)
	}
	second := opened(t, codex) // its checkpoint goes with the next message
	limit := func(state string) {
		second.Events <- agent.Event{Type: "turn_started"}
		second.Events <- agent.Event{Type: "failure", Status: state, Account: &agent.AccountObservation{State: state, ResetAt: time.Now().Add(time.Hour).Unix()}}
		second.Events <- agent.Event{Type: "turn_ended", Status: "failed"}
	}
	limit("exhausted")
	select {
	case <-claude.opened:
		t.Fatal("left Codex while its first account could take work")
	case <-time.After(300 * time.Millisecond):
	}
	if err := b.Accounts.Observe("a", agent.AccountObservation{State: "exhausted", ResetAt: time.Now().Add(time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	limit("exhausted")
	if next := opened(t, claude); next.Open.Profile != "claude-default" {
		t.Fatalf("%+v", next.Open)
	}
}

// A brief the engine did not take (a delivery that timed out) is kept with
// the new conversation: a retry of the same request delivers that brief there
// once, forgets it, and opens nothing more. What is not a top-level coding
// conversation is not continued.
func TestContinueElsewhereRetryDeliversTheKeptBriefAndRefusesAssistants(t *testing.T) {
	service, _ := collectionService(t)
	b := service.Bench
	codex, claude := codexAndClaude(t, b)
	ctx := context.Background()
	r, err := service.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "a", Cwd: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	id := r.Session.Id
	oneTurn(t, service, id, opened(t, codex), "Fix the docs links", "Fixed two of three.")
	e, _ := b.Get(id)
	until(t, "turn not ended", func() bool { return !e.Engine.Snapshot().Busy })
	first, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: id, ProfileId: "claude-default", RequestKey: "retry", Brief: "Carry on with the third link."})
	if err != nil || first.Warning != "" {
		t.Fatalf("%+v %v", first, err)
	}
	next := opened(t, claude)
	sent := delivered(t, next)
	if !strings.Contains(sent.Text, "Carry on with the third link.") || sent.Origin == nil {
		t.Fatalf("%+v", sent)
	}
	if saved, err := b.History.Get(ctx, first.Session.Id); err != nil || saved.ContinuationBrief != "" {
		t.Fatalf("a delivered brief is not forgotten: %v", err)
	}
	// As if the engine took it but the answer never came back (a timeout):
	// the exact brief is still kept, unconfirmed.
	kept := sent.Text
	created, _ := b.Get(first.Session.Id)
	if err := b.History.Amend(ctx, created.ID, func(r *sessionstore.Record) { r.ContinuationBrief = kept }); err != nil {
		t.Fatal(err)
	}
	created.Saved.ContinuationBrief = kept
	again, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: id, ProfileId: "claude-default", RequestKey: "retry", Brief: "Carry on with the third link."})
	if err != nil || again.Warning != "" || again.Session.Id != first.Session.Id || len(claude.opened) != 0 {
		t.Fatalf("a retry must go to the same conversation: %+v %v", again, err)
	}
	// The engine knows that operation: the agent gets it once, not twice.
	select {
	case op := <-next.Applied:
		t.Fatalf("the brief was sent twice: %+v", op.ID)
	case <-time.After(200 * time.Millisecond):
	}
	if saved, err := b.History.Get(ctx, first.Session.Id); err != nil || saved.ContinuationBrief != "" {
		t.Fatalf("the kept brief is not forgotten once confirmed: %v", err)
	}
	// A third try is the same conversation, and sends nothing again.
	if third, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: id, ProfileId: "claude-default", RequestKey: "retry", Brief: "Carry on with the third link."}); err != nil || third.Session.Id != first.Session.Id || len(next.Applied) != 0 {
		t.Fatalf("%+v %v", third, err)
	}
	if _, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: id, ProfileId: "claude-default", RequestKey: strings.Repeat("k", 101)}); err == nil {
		t.Fatal("a request key the engine cannot name an operation with")
	}
	help, err := service.OpenAssistant(ctx, &pb.OpenAssistantRequest{ProfileId: "a", Purpose: "help"})
	if err != nil {
		t.Fatal(err)
	}
	opened(t, codex)
	if _, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: help.Session.Id, ProfileId: "claude-default", RequestKey: "help"}); err == nil {
		t.Fatal("an assistant conversation was continued as a coding one")
	}
}

// A subscription out of the model a conversation was refused at cannot take
// it, though it still serves other models: the policy continues elsewhere.
func TestContinueInLooksPastSubscriptionsOutOfTheSameModel(t *testing.T) {
	for used, continues := range map[float64]bool{100: true, 40: false} {
		service, _ := collectionService(t)
		b := service.Bench
		codex, claude := codexAndClaude(t, b)
		if err := b.Accounts.Observe("codex-default", agent.AccountObservation{State: "available", Windows: []agent.UsageWindow{{Name: agent.FableWindow, UsedPercent: used, ResetAt: time.Now().Add(time.Hour).Unix()}}}); err != nil {
			t.Fatal(err)
		}
		policyContinuesIn(t, b, "claude")
		r, err := service.OpenSession(context.Background(), &pb.OpenSessionRequest{ProfileId: "a", Cwd: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		n := opened(t, codex)
		oneTurn(t, service, r.Session.Id, n, "Migrate the billing tables", "Wrote the migration.")
		n.Events <- agent.Event{Type: "turn_started"}
		n.Events <- agent.Event{Type: "failure", Status: "exhausted", Account: &agent.AccountObservation{State: "exhausted", Reason: agent.FableEventWindow, ResetAt: time.Now().Add(time.Hour).Unix()}}
		n.Events <- agent.Event{Type: "turn_ended", Status: "failed"}
		select {
		case <-claude.opened:
			if !continues {
				t.Fatal("moved to another agent while a subscription with room was left")
			}
		case <-time.After(2 * time.Second):
			if continues {
				t.Fatal("a subscription out of the same model kept the conversation waiting")
			}
		}
	}
}

// A conversation that ran many commands with long command lines (scripts
// passed to a shell) still hands over: the Runner's evidence is a bounded summary,
// so the brief fits in the one message that carries it.
func TestContinueElsewhereDeliversTheBriefAfterManyLongCommands(t *testing.T) {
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
	oneTurn(t, service, id, opened(t, codex), "Run the checks", "Ran them.")
	e, _ := b.Get(id)
	until(t, "turn not ended", func() bool { return !e.Engine.Snapshot().Busy })
	// As an agent's own shell tool runs them: the script is an argument.
	// Together, far more than a message may hold.
	script := "true # " + strings.Repeat("checking the next file; ", 2600)
	for i := range 20 {
		command, err := b.Commands.Start(commands.Spec{SessionID: id, Title: fmt.Sprint("check ", i), Cwd: cwd, Argv: []string{"sh", "-c", script}})
		if err != nil {
			t.Fatal(err)
		}
		if status, err := command.Wait(ctx); err != nil || !status.Done {
			t.Fatalf("command did not finish: %+v %v", status, err)
		}
	}
	if evidence, _ := json.Marshal(b.Commands.List(id)); len(evidence) < 1<<20 {
		t.Fatalf("the commands take %d bytes: not more than a message holds", len(evidence))
	}
	got, err := service.ContinueElsewhere(ctx, &pb.ContinueElsewhereRequest{SourceSessionId: id, ProfileId: "claude-default", RequestKey: "long"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Warning != "" {
		t.Fatalf("the brief was not delivered: %s", got.Warning)
	}
	brief := delivered(t, opened(t, claude))
	if len(brief.Text) > 256<<10 {
		t.Fatalf("the brief is %d bytes", len(brief.Text))
	}
	for _, want := range []string{"Run the checks", "Where the work stands", "check 19", "true # checking the next file", "… [shortened]", cwd} {
		if !strings.Contains(brief.Text, want) {
			t.Fatalf("brief lacks %q", want)
		}
	}
}
