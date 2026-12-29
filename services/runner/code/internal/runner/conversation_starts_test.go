package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
)

// startFixture is requestFixture's workspace and agent, with the asking
// agent's own native session kept (a started conversation opens another).
func startFixture(t *testing.T) (*requestFixture, *agenttest.Session) {
	t.Helper()
	f := newRequestFixture(t)
	f.b.conversationStarts.grace = 20 * time.Millisecond
	return f, f.fake.Session
}

func (f *requestFixture) askStart(t *testing.T, ask ConversationStartAsk) ConversationStart {
	t.Helper()
	ask.Session = f.agent.ID
	r, err := f.b.RequestConversationStart(context.Background(), ask)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// appliedOp waits for the operation a native session receives with id.
func appliedOp(t *testing.T, s *agenttest.Session, id string) agent.Operation {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case op := <-s.Applied:
			if op.ID == id {
				return op
			}
		case <-deadline:
			t.Fatalf("no operation %q", id)
		}
	}
}

// Every coding agent is told, in one line of its briefing, how to start
// another conversation and that the person approves it in one click.
func TestEveryAgentIsToldHowToStartAConversation(t *testing.T) {
	f, _ := startFixture(t)
	brief := f.b.briefing()
	if !strings.Contains(brief, "lazybox conversation new --title") || !strings.Contains(brief, "the person approves it in one click") {
		t.Fatalf("briefing: %s", brief)
	}
	if !strings.Contains(brief, "## Your Lazybox workspace") {
		t.Fatal("the command briefing is gone")
	}
}

// Without a grant, asking starts nothing: the request waits in the asking
// conversation. Start opens a peer conversation with the brief and who asked
// for it; the waiting agent collects the answer. Decline tells the agent why.
func TestAnAgentAsksThePersonToStartAConversation(t *testing.T) {
	f, asker := startFixture(t)
	ctx := context.Background()
	r := f.askStart(t, ConversationStartAsk{Title: "Review every module", Brief: "Review each module; done when each has a findings list.", Reason: "the person asked for it in chat", Model: "fable-5.2"})
	if r.State != StartPending || r.Mode != "same" || r.Profile != "claude-default" || r.Provider != "claude" || r.Model != "claude-fable-5-2" || r.SharedWith != 1 || r.From == "" {
		t.Fatalf("request: %+v", r)
	}
	if pending := f.b.PendingConversationStarts(f.agent); len(pending) != 1 || pending[0].ID != r.ID {
		t.Fatalf("pending: %+v", pending)
	}
	before := len(f.b.List())

	// The agent waits; the person starts it, with a better title.
	waited := make(chan ConversationStart, 1)
	go func() {
		got, err := f.b.WaitConversationStart(ctx, r.ID, 5*time.Second)
		if err != nil {
			t.Error(err)
		}
		waited <- got
	}()
	until(t, "the agent waits", func() bool {
		f.b.conversationStarts.mu.Lock()
		defer f.b.conversationStarts.mu.Unlock()
		return f.b.conversationStarts.waiting[r.ID] == 1
	})
	started, err := f.b.AnswerConversationStart(ctx, r.ID, ConversationStartAnswer{Decision: "start", Title: "Review all modules"})
	if err != nil {
		t.Fatal(err)
	}
	if started.State != StartStarted || started.StartedSession == "" || started.StartedTitle != "Review all modules" || started.StartedWorkspace != f.workspace.ID {
		t.Fatalf("started: %+v", started)
	}
	if len(f.b.List()) != before+1 {
		t.Fatal("no conversation was opened")
	}
	peer := f.fake.Session
	if peer == asker {
		t.Fatal("the peer is the asker")
	}
	brief := appliedOp(t, peer, "conversation-start-"+r.ID)
	if brief.Origin == nil || brief.Origin.Kind != agent.OriginConversationBrief || brief.Origin.Conversation != conversationOf(f.agent) ||
		!strings.Contains(brief.Text, "Review each module") || !strings.Contains(brief.Text, "at the person's request: the person asked for it in chat") || !strings.Contains(brief.Text, "not its sub-agent") {
		t.Fatalf("brief: %+v", brief)
	}
	e, err := f.b.Get(started.StartedSession)
	if err != nil {
		t.Fatal(err)
	}
	if e.CollectionID != f.workspace.ID || e.Options.Permission != f.agent.Options.Permission || e.Options.Model != "claude-fable-5-2" {
		t.Fatalf("peer: workspace %s permission %q model %q", e.CollectionID, e.Options.Permission, e.Options.Model)
	}
	// A peer, not a child: no lineage.
	if _, child := f.b.LineageOf(e, started.StartedTitle); child {
		t.Fatal("a peer conversation has a parent")
	}
	if line, ok := f.b.LineageOf(e, "Review · Fable preview"); !ok || line.Role != "review-peer" || line.Parent != conversationOf(f.agent) {
		t.Fatalf("review peer placement: %+v, %t", line, ok)
	}
	if _, ok := f.b.LineageOf(f.agent, "Review · Fable preview"); ok {
		t.Fatal("a title alone invented a parent")
	}
	got := <-waited
	if got.State != StartStarted || !got.Told {
		t.Fatalf("waited: %+v", got)
	}
	if _, err = f.b.AnswerConversationStart(ctx, r.ID, ConversationStartAnswer{Decision: "decline"}); err == nil || !strings.Contains(err.Error(), "already started") {
		t.Fatalf("answered twice: %v", err)
	}
	if len(f.b.PendingConversationStarts(f.agent)) != 0 {
		t.Fatal("still pending")
	}

	// Declined while the agent does not wait: it is told, with the reason.
	declined := f.askStart(t, ConversationStartAsk{Title: "Rewrite the parser", Brief: "From scratch."})
	if _, err = f.b.AnswerConversationStart(ctx, declined.ID, ConversationStartAnswer{Decision: "decline", Reason: "not now"}); err != nil {
		t.Fatal(err)
	}
	note := appliedOp(t, asker, "conversation-note-"+declined.ID)
	if note.Origin == nil || note.Origin.Kind != agent.OriginConversationDeclined || !strings.Contains(note.Text, "declined starting the conversation “Rewrite the parser”. Their reason: not now") {
		t.Fatalf("note: %+v", note)
	}
	if got, _ := f.b.GetConversationStart(declined.ID); got.State != StartDeclined || got.DeclineReason != "not now" || !got.Told {
		t.Fatalf("declined: %+v", got)
	}
}

// At most three requests wait per conversation; the same title asked again
// is the same request; a malformed one is refused; an unanswered one expires.
func TestConversationStartRequestsAreBounded(t *testing.T) {
	f, _ := startFixture(t)
	ctx := context.Background()
	first := f.askStart(t, ConversationStartAsk{Title: "One", Brief: "b"})
	if again := f.askStart(t, ConversationStartAsk{Title: "one", Brief: "other words"}); again.ID != first.ID {
		t.Fatal("the same title asked twice is two requests")
	}
	f.askStart(t, ConversationStartAsk{Title: "Two", Brief: "b"})
	f.askStart(t, ConversationStartAsk{Title: "Three", Brief: "b"})
	if _, err := f.b.RequestConversationStart(ctx, ConversationStartAsk{Session: f.agent.ID, Title: "Four", Brief: "b"}); !errors.Is(err, ErrConversationStartLimit) {
		t.Fatalf("a fourth: %v", err)
	}
	for _, bad := range []ConversationStartAsk{
		{Title: "", Brief: "b"},
		{Title: "No brief"},
		{Title: "Two\nlines", Brief: "b"},
		{Title: "Where", Brief: "b", Workspace: "elsewhere"},
		{Title: "Who", Brief: "b", Provider: "nobody"},
		{Title: "Which", Brief: "b", Artifact: "missing"},
		{Title: "Long", Brief: strings.Repeat("x", maxStartBrief+1)},
	} {
		bad.Session = f.agent.ID
		if _, err := f.b.RequestConversationStart(ctx, bad); !errors.Is(err, ErrInvalidConversationStart) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := f.b.AnswerConversationStart(ctx, first.ID, ConversationStartAnswer{Decision: "maybe"}); !errors.Is(err, ErrInvalidConversationStart) {
		t.Fatalf("a decision that is neither: %v", err)
	}
	f.b.conversationStarts.now = func() time.Time { return time.Now().Add(conversationStartTTL + time.Minute) }
	if got, _ := f.b.GetConversationStart(first.ID); got.State != StartExpired {
		t.Fatalf("not expired: %+v", got)
	}
	if _, err := f.b.AnswerConversationStart(ctx, first.ID, ConversationStartAnswer{Decision: "start"}); err == nil {
		t.Fatal("started an expired request")
	}
}

// A brief published as an artifact goes with the conversation: in this
// workspace by reference, in a new workspace as a copy there.
func TestABriefArtifactGoesWithTheConversation(t *testing.T) {
	f, asker := startFixture(t)
	ctx := context.Background()
	doc, err := f.b.Artifacts.Put(f.workspace.ID, artifacts.Put{Title: "Module review spec", Kind: "spec", Format: "json", Content: `{"schema":"spec.v1","problem":"Review","requirements":["Every module"],"acceptanceCriteria":["Coverage"]}`, Author: artifacts.Author{Kind: "agent", SessionID: f.agent.ID}})
	if err != nil {
		t.Fatal(err)
	}
	r := f.askStart(t, ConversationStartAsk{Title: "Review modules", Artifact: doc.ID, Workspace: "new"})
	if r.ArtifactTitle != "Module review spec" || r.ArtifactVersion != 1 || r.Mode != "new" {
		t.Fatalf("request: %+v", r)
	}
	if _, err := f.b.Artifacts.Put(f.workspace.ID, artifacts.Put{ID: doc.ID, Content: strings.Replace(doc.Content, "Every module", "One module", 1)}); err != nil {
		t.Fatal(err)
	}
	started, err := f.b.AnswerConversationStart(ctx, r.ID, ConversationStartAnswer{Decision: "start"})
	if err != nil {
		t.Fatal(err)
	}
	if started.StartedWorkspace == "" || started.StartedWorkspace == f.workspace.ID {
		t.Fatalf("not a new workspace: %+v", started)
	}
	copies, err := f.b.Artifacts.List(started.StartedWorkspace)
	if err != nil || len(copies) != 1 || copies[0].Title != "Module review spec" {
		t.Fatalf("copied: %+v %v", copies, err)
	}
	copy, err := f.b.Artifacts.Get(started.StartedWorkspace, copies[0].ID, 1)
	if err != nil || copy.Format != "json" || copy.Content != doc.Content {
		t.Fatalf("approved typed brief: %+v %v", copy, err)
	}
	brief := appliedOp(t, f.fake.Session, "conversation-start-"+r.ID)
	if !strings.Contains(brief.Text, "lazybox artifact get "+copies[0].ID+" --version 1") {
		t.Fatalf("brief does not name the copy: %s", brief.Text)
	}
	note := appliedOp(t, asker, "conversation-note-"+r.ID)
	if !strings.Contains(note.Text, "lazybox artifact list --collection "+started.StartedWorkspace) ||
		!strings.Contains(note.Text, "From peer "+r.ID) || !strings.Contains(brief.Text, "From starter "+r.ID) {
		t.Fatalf("mismatched delayed handoff: %q, %q", note.Text, brief.Text)
	}
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestFullAccessConversationStart(t *testing.T) {
	f, _ := startFixture(t)
	ctx := context.Background()
	f.b.Adapters["codex"] = &agenttest.Adapter{}
	asker, err := f.b.OpenCollection("codex-default", f.workspace.ID, "", accounts.Options{}, "direct", "")
	if err != nil {
		t.Fatal(err)
	}
	f.agent = asker
	if err := f.b.remember(ctx, f.agent, "yolo", false); err != nil {
		t.Fatal(err)
	}
	ask := ConversationStartAsk{Provider: "claude", Title: "Factory roadmap review", Brief: "Review the roadmap", Model: "fable-5.2"}
	r := f.askStart(t, ask)
	if r.State != StartStarted || r.StartedWorkspace != f.workspace.ID || r.StartedSession == "" || !r.Told || len(f.b.PendingConversationStarts(f.agent)) != 0 {
		t.Fatalf("expected immediate handoff, got %+v", r)
	}
	peer, err := f.b.Get(r.StartedSession)
	if err != nil || peer.Options.Permission != "yolo" || peer.Options.Model != "claude-fable-5-2" {
		t.Fatalf("peer lost access or model: %v", err)
	}
	op := appliedOp(t, f.fake.Session, "conversation-start-"+r.ID)
	_, line, _ := startOutcome(r)
	if !strings.Contains(line, "Full access") || strings.Contains(op.Text, "person approved") || !strings.Contains(op.Text, r.ID) {
		t.Fatalf("incorrect attribution or missing handoff: %s / %s", line, op.Text)
	}
	if _, err := f.b.AnswerConversationStart(ctx, r.ID, ConversationStartAnswer{Decision: "start"}); err == nil {
		t.Fatal("a direct start was answerable again")
	}
	f.fake.Session.Events <- agent.Event{Type: "turn_started"}
	f.fake.Session.Events <- agent.Event{Type: "message_delta", Text: "Reviewed"}
	f.fake.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed", SessionID: "thread"}
	until(t, "initial review finished", func() bool { return !peer.Engine.Snapshot().Busy })
	follow := ConversationStartAsk{Workspace: "follow-up", PeerStartID: r.ID, Brief: "Check the updated draft"}
	sent := f.askStart(t, follow)
	if !sent.Direct || sent.State != StartStarted || sent.StartedSession != peer.ID || !sent.ReturnPending || len(f.b.PendingConversationStarts(asker)) != 0 {
		t.Fatalf("expected a direct follow-up to the same peer: %+v", sent)
	}
	message := appliedOp(t, f.fake.Session, "conversation-start-"+sent.ID)
	if !strings.Contains(message.Text, follow.Brief) || !strings.Contains(message.Text, "Full access") || strings.Contains(message.Text, "Approved") {
		t.Fatal(message.Text)
	}
	ask.Workspace = "new"
	if got := f.askStart(t, ask); got.State != StartPending {
		t.Fatal("Full access crossed the workspace boundary")
	}
	if err := f.b.remember(ctx, f.agent, "read-only", false); err != nil {
		t.Fatal(err)
	}
	if got := f.askStart(t, follow); got.State != StartPending || got.Direct {
		t.Fatal("the peer's full access must not authorize the starter")
	}
	ask.Workspace = "same"
	if got := f.askStart(t, ask); got.State != StartPending {
		t.Fatal("a narrower permission started a peer")
	}
}

func TestPeerResultAfterQuotaRetry(t *testing.T) {
	f, asker := startFixture(t)
	ctx := context.Background()
	r := f.askStart(t, ConversationStartAsk{Title: "Roadmap review", Brief: "Review the roadmap"})
	started, err := f.b.AnswerConversationStart(ctx, r.ID, ConversationStartAnswer{Decision: "start"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.b.WaitConversationStart(ctx, r.ID, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	e, err := f.b.Get(started.StartedSession)
	if err != nil {
		t.Fatal(err)
	}
	peer := f.fake.Session
	appliedOp(t, peer, "conversation-start-"+r.ID)
	peer.Events <- agent.Event{Type: "turn_started"}
	peer.Events <- agent.Event{Type: "message_delta", Text: "quota exhausted"}
	peer.Events <- agent.Event{Type: "turn_ended", Status: "failed", SessionID: "peer-thread"}
	until(t, "quota failure", func() bool { return !e.Engine.Snapshot().Busy })
	e, err = f.b.restart(ctx, e)
	if err != nil {
		t.Fatal(err)
	}
	if e.ID == started.StartedSession || conversationOf(e) != started.StartedConversation {
		t.Fatal("restart did not preserve conversation identity")
	}
	peer = f.fake.Session
	if _, err := e.Engine.Apply(ctx, agent.Operation{ID: "retry", Kind: agent.Message, Text: "retry"}); err != nil {
		t.Fatal(err)
	}
	appliedOp(t, peer, "retry")
	peer.Events <- agent.Event{Type: "turn_started"}
	peer.Events <- agent.Event{Type: "message_delta", Text: "Review ready "}
	peer.Events <- agent.Event{Type: "message_delta", Text: "private", AgentID: "child"}
	peer.Events <- agent.Event{Type: "message_delta", Text: "report@2"}
	peer.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	op := appliedOp(t, asker, "conversation-result-"+r.ID)
	if op.Origin == nil || op.Origin.Kind != "conversation_result" || op.Origin.Conversation != started.StartedConversation ||
		!strings.Contains(op.Text, "Review ready report@2") || strings.Contains(op.Text, "quota exhausted") || strings.Contains(op.Text, "private") {
		t.Fatalf("wrong result: %+v", op)
	}
	s := f.b.conversationStarts
	until(t, "result receipt", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.items[r.ID].ReturnPending
	})
	reopened, err := openConversationStarts(s.path)
	if err != nil || reopened.items[r.ID] == nil || reopened.items[r.ID].ReturnPending {
		t.Fatalf("result could be delivered again after restart: %v", err)
	}
	f.b.returnPeerResult(e, "retry")
	if f.agent.Engine.Snapshot().Queued != 0 {
		t.Fatal("duplicate reply queued")
	}
}

func TestPeerFollowUp(t *testing.T) {
	f, asker := startFixture(t)
	ctx := t.Context()
	original := f.askStart(t, ConversationStartAsk{Title: "Runner", Brief: "Implement", Workspace: "new"})
	approved, err := f.b.AnswerConversationStart(ctx, original.ID, ConversationStartAnswer{Decision: "start"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.b.WaitConversationStart(ctx, original.ID, time.Second); err != nil {
		t.Fatal(err)
	}
	peer := f.fake.Session
	appliedOp(t, peer, "conversation-start-"+original.ID)
	finish := func(text string) {
		peer.Events <- agent.Event{Type: "turn_started"}
		peer.Events <- agent.Event{Type: "message_delta", Text: text}
		peer.Events <- agent.Event{Type: "turn_ended", Status: "completed", SessionID: "thread"}
	}
	finish("implemented")
	appliedOp(t, asker, "conversation-result-"+original.ID)
	target, err := f.b.Get(approved.StartedSession)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.b.ConversationPeers("missing"); err == nil {
		t.Fatal("unknown starter accepted")
	}
	peers, err := f.b.ConversationPeers(f.agent.ID)
	if err != nil || len(peers) != 1 || peers[0].StartID != original.ID || peers[0].Workspace == f.workspace.ID {
		t.Fatalf("peers %v: %v", peers, err)
	}
	ask := ConversationStartAsk{Workspace: "follow-up", PeerStartID: original.ID, Brief: "Ask Claude to review this PR"}
	ask.Session = target.ID
	if _, err = f.b.RequestConversationStart(ctx, ask); err == nil {
		t.Fatal("unrelated conversation used the reference")
	}
	before := len(f.b.List())
	request := f.askStart(t, ask)
	if request.State != StartPending || request.Peer == nil || request.Peer.Conversation != approved.StartedConversation {
		t.Fatal(request)
	}
	if err := f.b.remember(ctx, f.agent, "yolo", false); err != nil {
		t.Fatal(err)
	}
	f.b.allowWaiting(ctx, f.agent, "full")
	if again := f.askStart(t, ask); again.ID != request.ID || again.State != StartPending || again.Direct {
		t.Fatal("Full access must leave the cross-workspace follow-up pending")
	}
	for _, bad := range []ConversationStartAnswer{{Decision: "start"}, {Decision: "start", ConfirmPeerStartID: "other"}, {Decision: "start", ConfirmPeerStartID: original.ID, Workspace: "new"}} {
		if _, err = f.b.AnswerConversationStart(ctx, request.ID, bad); err == nil {
			t.Fatal("unconfirmed or edited message")
		}
	}
	store := f.b.conversationStarts
	store.mu.Lock()
	store.starting[request.ID] = true
	store.mu.Unlock()
	if _, err = f.b.AnswerConversationStart(ctx, request.ID, ConversationStartAnswer{Decision: "decline"}); err == nil {
		t.Fatal("declined a follow-up during delivery")
	}
	store.mu.Lock()
	delete(store.starting, request.ID)
	store.mu.Unlock()
	sent, err := f.b.AnswerConversationStart(ctx, request.ID, ConversationStartAnswer{Decision: "start", ConfirmPeerStartID: original.ID})
	if err != nil || sent.StartedSession != target.ID || len(f.b.List()) != before {
		t.Fatalf("wrong peer %+v %v", sent, err)
	}
	if _, err = f.b.WaitConversationStart(ctx, request.ID, time.Second); err != nil {
		t.Fatal(err)
	}
	op := appliedOp(t, peer, "conversation-start-"+request.ID)
	if op.Origin == nil || op.Origin.Conversation != conversationOf(f.agent) || !strings.Contains(op.Text, ask.Brief) {
		t.Fatal(op)
	}
	f.b.returnPeerResult(target, "conversation-start-"+original.ID)
	finish("Claude review ready")
	until(t, "follow-up reply", func() bool { r, _ := f.b.conversationStarts.get(request.ID); return !r.ReturnPending })
	if got := f.agent.Engine.Snapshot().Queued; got != 1 {
		t.Fatalf("expected exactly one queued follow-up reply, got %d", got)
	}
	peers, err = f.b.ConversationPeers(f.agent.ID)
	if err != nil || len(peers) != 1 {
		t.Fatalf("follow-up duplicated peer: %v %v", peers, err)
	}
}

func TestPeerLinkOutlivesReceipt(t *testing.T) {
	path := t.TempDir() + "/starts.json"
	s, err := openConversationStarts(path)
	if err != nil {
		t.Fatal(err)
	}
	old := s.now().Add(-conversationStartRetention - time.Hour)
	start := &ConversationStart{ID: "start-original", Conversation: "starter", Workspace: "A", StartedConversation: "peer", StartedWorkspace: "B", StartedSession: "session", StartedTitle: "Review", State: StartStarted, Brief: "private", ResolvedAt: old}
	s.items[start.ID] = start
	s.items["ask"] = &ConversationStart{ID: "ask", Peer: &PeerLink{StartID: start.ID}, State: StartStarted, ResolvedAt: old, StartedConversation: "peer"}
	if err = s.saveLocked(); err != nil {
		t.Fatal(err)
	}
	restored, err := openConversationStarts(path)
	if err != nil {
		t.Fatal(err)
	}
	b := &Bench{conversationStarts: restored}
	if _, ok := b.LineageOf(&Execution{ID: "peer", CollectionID: "B"}, "Review · Fable preview"); ok {
		t.Fatal("a cross-workspace peer gained a local parent")
	}
	got, err := restored.get(start.ID)
	if err != nil || got.link() != start.link() || !got.peerOf("starter", "A") || got.Brief != "" || len(restored.items) != 1 {
		t.Fatalf("routing reference %+v, %v", got, err)
	}
}

func TestReviewPeerIndexOnRestartAndAuthorWithReviews(t *testing.T) {
	path := t.TempDir() + "/starts.json"
	s, err := openConversationStarts(path)
	if err != nil {
		t.Fatal(err)
	}
	s.items["original"] = &ConversationStart{ID: "original", Conversation: "starter", Workspace: "A", StartedWorkspace: "A", StartedConversation: "peer", State: StartStarted}
	if err := s.saveLocked(); err != nil {
		t.Fatal(err)
	}
	restored, err := openConversationStarts(path)
	if err != nil {
		t.Fatal(err)
	}
	store, err := reviews.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &Bench{conversationStarts: restored, Reviews: store}
	e := &Execution{ID: "peer", CollectionID: "A"}
	if line, ok := b.LineageOf(e, "Review · Changes"); !ok || line.Parent != "starter" {
		t.Fatalf("lost restored routing: %+v", line)
	}
	if _, err = store.CreateRun("A", reviews.Run{SourceSession: "peer", ReviewerSession: "child"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.LineageOf(e, "Review · Changes"); ok {
		t.Fatal("a reviewer would be hidden beyond the single level of nesting")
	}
}

func TestFullAccessPendingPeerFollowUp(t *testing.T) {
	for _, transition := range []string{"live", "retry", "restart", "successor retry", "changed peer", "plan exit", "claimed"} {
		t.Run(transition, func(t *testing.T) {
			f, _ := startFixture(t)
			ctx := t.Context()
			adapter := &agenttest.Adapter{LivePermission: true}
			provider := "codex"
			options := accounts.Options{Permission: "ask"}
			if transition == "plan exit" {
				provider, options.Workflow = "claude", "plan"
				f.fake = adapter
			}
			f.b.Adapters[provider] = adapter
			starter, err := f.b.OpenCollection(provider+"-default", f.workspace.ID, "", options, "direct", "")
			if err != nil {
				t.Fatal(err)
			}
			f.agent = starter
			session := adapter.Session
			f.b.conversationStarts.grace = time.Hour
			original := f.askStart(t, ConversationStartAsk{Provider: "claude", Title: "Review · Report", Brief: "Review", Model: "fable-5.2"})
			peer, err := f.b.AnswerConversationStart(ctx, original.ID, ConversationStartAnswer{Decision: "start"})
			if err != nil {
				t.Fatal(err)
			}
			appliedOp(t, f.fake.Session, "conversation-start-"+original.ID)
			f.fake.Session.Events <- agent.Event{Type: "turn_started"}
			f.fake.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed", SessionID: "thread"}
			target, err := f.b.Get(peer.StartedSession)
			if err != nil {
				t.Fatal(err)
			}
			until(t, "peer idle", func() bool { return !target.Engine.Snapshot().Busy })
			ask := ConversationStartAsk{Workspace: "follow-up", PeerStartID: original.ID, Brief: "Send all findings"}
			pending := f.askStart(t, ask)
			if pending.State != StartPending {
				t.Fatal(pending.State)
			}
			wantPermission := pending.Permission
			switch transition {
			case "plan exit":
				session.Events <- agent.Event{Type: "approval", RequestID: "exit", Text: "ExitPlanMode"}
				var exit string
				until(t, "plan exit", func() bool {
					for id := range starter.Engine.Snapshot().Pending {
						exit = id
					}
					return exit != ""
				})
				_, err = f.b.SetPermission(ctx, starter, "full", "yolo", exit)
			case "live", "changed peer":
				if transition == "changed peer" {
					wantPermission = "read-only"
					if err := f.b.remember(ctx, target, wantPermission, false); err != nil {
						t.Fatal(err)
					}
					if _, err := f.b.AnswerConversationStart(ctx, pending.ID, ConversationStartAnswer{Decision: "start", ConfirmPeerStartID: original.ID}); err == nil {
						t.Fatal("accepted outdated manual confirmation")
					}
				}
				_, err = f.b.SetPermission(ctx, starter, "full", "yolo", "")
			case "restart", "successor retry":
				session.Events <- agent.Event{Type: "turn_started", TurnID: "t"}
				session.Events <- agent.Event{Type: "turn_ended", TurnID: "t", Status: "completed", SessionID: "starter-thread"}
				until(t, "resumable starter", func() bool { return starter.Engine.Snapshot().Reference != "" && !starter.Engine.Snapshot().Busy })
				if transition == "restart" {
					_, err = f.b.RestartWithPermission(ctx, starter, "yolo")
					break
				}
				f.agent, err = f.b.RestartWithPermission(ctx, starter, "ask")
				if err != nil {
					t.Fatal(err)
				}
				fallthrough
			default:
				if err := f.b.remember(ctx, f.agent, "yolo", false); err != nil {
					t.Fatal(err)
				}
				if transition == "claimed" {
					store := f.b.conversationStarts
					store.mu.Lock()
					store.starting[pending.ID] = true
					store.mu.Unlock()
					cancelled, cancel := context.WithCancel(ctx)
					cancel()
					ask.Session = starter.ID
					if _, err := f.b.RequestConversationStart(cancelled, ask); !errors.Is(err, context.Canceled) {
						t.Fatalf("retry should wait for current decision: %v", err)
					}
					store.mu.Lock()
					delete(store.starting, pending.ID)
					store.mu.Unlock()
				}
				if got := f.askStart(t, ask); got.ID != pending.ID || !got.Told {
					t.Fatalf("retry must collect the original receipt once: %s told=%v", got.ID, got.Told)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := f.b.GetConversationStart(pending.ID)
			if err != nil || got.State != StartStarted || !got.Direct || got.StartedSession != target.ID || got.Permission != wantPermission {
				t.Fatalf("follow-up state %s, direct %v: %v", got.State, got.Direct, err)
			}
			if transition == "claimed" {
				// A retry reserved the pending card just before another send won.
				receipt, err := f.b.sendPendingFollowUp(ctx, pending, directFollowUp{session: starter.ID, collect: true})
				if err != nil || receipt.ID != got.ID || !receipt.Told || receipt.State != StartStarted {
					t.Fatalf("retry missed concurrent receipt: %v", err)
				}
			}
			op := appliedOp(t, f.fake.Session, "conversation-start-"+pending.ID)
			if !strings.Contains(op.Text, "Full access follow-up") || !strings.Contains(op.Text, ask.Brief) {
				t.Fatal(op.Text)
			}
			if _, err := f.b.AnswerConversationStart(ctx, pending.ID, ConversationStartAnswer{Decision: "start", ConfirmPeerStartID: original.ID}); err == nil {
				t.Fatal("old card could resend the message")
			}
		})
	}
}
