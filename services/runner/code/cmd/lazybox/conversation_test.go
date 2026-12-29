package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// pendingStart is the asking conversation's waiting request to start one, or nil.
func (r *testRunner) pendingStart(session string) *pb.AgentEvent {
	for _, p := range r.session(session).Pending {
		if p.Type == "conversation_request" {
			return p
		}
	}
	return nil
}

// nextBrief is the first message of the next conversation the Runner opens.
func (r *testRunner) nextBrief(t *testing.T) (*agenttest.Session, string) {
	t.Helper()
	select {
	case native := <-r.provider.opened:
		select {
		case op := <-native.Applied:
			return native, op.Text
		case <-time.After(5 * time.Second):
			t.Fatal("the new conversation got no brief")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no conversation was opened")
	}
	return nil, ""
}

// What the user hit in the field: the person asks an agent, in its chat, to
// start a conversation. The agent asks; the person approves in one click and
// a peer conversation starts with the brief; or declines; or has not answered
// yet.
func TestAnAgentStartsAConversationThePersonApproves(t *testing.T) {
	r := newTestRunner(t)
	asker, native := r.open("Planner")
	env := agentEnv(t, native, asker.Id)

	if out := r.cli(env, "", "do", "conversation.new"); out.code != exitDenied || !strings.Contains(out.err.Error(), "lazybox conversation new --title") || r.pendingStart(asker.Id) != nil {
		t.Fatalf("agent window action should point to the request command without starting a conversation: %+v", out)
	}

	if out := r.cli(env, "", "conversation", "new", "--title", "Review all modules"); out.code != exitUsage || !strings.Contains(out.err.Error(), "--brief") {
		t.Fatalf("no brief: %+v", out)
	}

	// Approved: the command prints the new conversation and exits 0.
	done := make(chan result, 1)
	go func() {
		done <- r.cli(env, "", "conversation", "new", "--title", "Review all modules", "--brief", "Review every module; done when each has a findings list.", "--reason", "you asked in chat", "--timeout", "15s")
	}()
	until(t, "the request waits in the conversation", func() bool { return r.pendingStart(asker.Id) != nil })
	if out := r.cli(r.owner(), "", "inbox"); !strings.Contains(out.stdout, "Conversation: Start a conversation: Review all modules") {
		t.Fatalf("inbox: %+v", out)
	}
	if out := r.cli(r.owner(), "", "approve", r.pendingStart(asker.Id).RequestId); out.code != 0 || !strings.Contains(out.stdout, "Started “Review all modules”") {
		t.Fatalf("approve: %+v", out)
	}
	out := <-done
	if out.code != 0 || !strings.Contains(out.stdout, "Asked the person to start “Review all modules”") || !strings.Contains(out.stdout, "Started Review all modules (conversation ") || !strings.Contains(out.stdout, "in this workspace") {
		t.Fatalf("started: %+v", out)
	}
	if !strings.Contains(out.stdout, "From starter ") || !strings.Contains(out.stdout, "lazybox artifact list --collection "+asker.CollectionId) {
		t.Fatalf("missing handoff in start result: %s", out.stdout)
	}
	peer, brief := r.nextBrief(t)
	if !strings.Contains(brief, "Review every module") || !strings.Contains(brief, "The conversation “Planner” asked to start this one, at the person's request: you asked in chat") {
		t.Fatalf("brief: %s", brief)
	}
	if peer.Open.Cwd != native.Open.Cwd {
		t.Fatal("a peer in the same workspace works elsewhere")
	}

	listed := r.cli(env, "", "conversation", "peers")
	if listed.code != 0 || !strings.Contains(listed.stdout, "Review all modules") {
		t.Fatalf("listing: %+v", listed)
	}
	startID := strings.Fields(listed.stdout)[0]
	follow := r.cli(env, "Ask Claude for a second opinion.", "conversation", "ask", "--no-wait", startID, "-")
	pending := r.pendingStart(asker.Id)
	if follow.code != 0 || pending == nil || !strings.Contains(follow.stdout, "send a follow-up") {
		t.Fatalf("ask: %+v", follow)
	}
	if result := r.cli(r.owner(), "", "approve", pending.RequestId); result.code != 0 || !strings.Contains(result.stdout, "Sent follow-up") {
		t.Fatalf("confirm: %+v", result)
	}

	// Declined: exit 4 with the reason, read from stdin this time.
	go func() {
		done <- r.cli(env, "Rewrite the parser from scratch.", "conversation", "new", "--title", "Rewrite the parser", "--brief", "-", "--timeout", "15s")
	}()
	until(t, "the second request", func() bool { return r.pendingStart(asker.Id) != nil })
	if out := r.cli(r.owner(), "", "deny", "Planner"); out.code != 0 {
		t.Fatalf("deny: %+v", out)
	}
	if out = <-done; out.code != exitDenied || !strings.Contains(out.err.Error(), "the person declined starting “Rewrite the parser”") {
		t.Fatalf("declined: %+v", out)
	}

	// No answer in time: exit 5; the request stays open.
	if out = r.cli(env, "", "conversation", "new", "--title", "Write the docs", "--brief", "Docs.", "--timeout", "1s"); out.code != exitTimeout || !strings.Contains(out.err.Error(), "no answer yet") {
		t.Fatalf("no answer: %+v", out)
	}
	if out = r.cli(env, "", "conversation", "new", "--title", "Index the corpus", "--brief", "An index.", "--no-wait"); out.code != 0 {
		t.Fatalf("second pending conversation request: %+v", out)
	}
	// At most three wait at once.
	if out = r.cli(env, "", "conversation", "new", "--title", "Fix the build", "--brief", "b", "--no-wait"); out.code != 0 {
		t.Fatalf("third: %+v", out)
	}
	if out = r.cli(env, "", "conversation", "new", "--title", "One more", "--brief", "b", "--no-wait"); out.code == 0 || !strings.Contains(out.err.Error(), "already wait for the person") {
		t.Fatalf("fourth: %+v", out)
	}
}

func TestConversationStartOnRunnerWithoutRequestEndpoint(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	endpoint := filepath.Join(t.TempDir(), "endpoint.json")
	if err := os.WriteFile(endpoint, []byte(`{"url":"`+server.URL+`","token":"t"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := runPower(context.Background(), t, t.TempDir(), map[string]string{
		"LAZYBOX_V2_ENDPOINT": endpoint, "LAZYBOX_V2_SESSION_ID": "fixture",
	}, "", "conversation", "new", "--title", "TODO", "--brief", "Maintain the workspace TODO list.", "--no-wait")
	if out.code != exitUnavailable || !strings.Contains(out.err.Error(), "same Lazybox release") {
		t.Fatalf("unavailable request endpoint: %+v", out)
	}
}

func TestConversationReviewReason(t *testing.T) {
	now := time.Now()
	s := &pb.Session{Agents: []*pb.AgentActivity{{Id: "root", TurnEndedAtUnixMillis: now.Add(-5 * time.Minute).UnixMilli()}}}
	for message, want := range map[string]string{
		"Inspected dependencies.\nBlocked on service-postgres#268.\n": "Blocked on service-postgres#268. · 5m ago",
		"- Waiting for review\n```\n---\n| a | b |\n":                 "Waiting for review · 5m ago",
		"## Tests passed": "Tests passed · 5m ago",
		"* Done":          "Done · 5m ago",
		"```\n---\n  ":    "turn ended 5m ago",
		"":                "turn ended 5m ago",
	} {
		s.LastMessage = message
		if status, reason := state(s, now); status != stateReview || reason != want {
			t.Errorf("state(%q) = %q, %q; want review, %q", message, status, reason, want)
		}
	}
}

// A failed start must leave the brief and the request available for correction.
func TestConversationNewRepositoryRetry(t *testing.T) {
	r := newTestRunner(t)
	asker, native := r.open("Planner")
	env := agentEnv(t, native, asker.Id)
	target := t.TempDir()
	gitFixture(t, target, "init", "-b", "trunk")
	gitFixture(t, target, "commit", "--allow-empty", "-m", "initial")
	ctx := context.Background()
	added, err := r.service.AddLocalRepository(ctx, &pb.AddLocalRepositoryRequest{Path: target})
	if err != nil {
		t.Fatal(err)
	}
	out := r.cli(env, "", "conversation", "new", "--workspace", "new", "--repo", added.Repository.GitIdentity, "--start-from", "main", "--title", "Release", "--brief", "Verify the release", "--no-wait")
	if out.code != 0 {
		t.Fatal(out.err)
	}
	pending := r.pendingStart(asker.Id)
	if pending == nil {
		t.Fatal("expected pending request")
	}
	answer := &pb.AnswerConversationStartRequest{RequestId: pending.RequestId, Decision: "start"}
	if _, err := r.service.AnswerConversationStart(ctx, answer); err == nil {
		t.Fatal("unexpected start from missing main")
	}
	branch := "trunk"
	answer.StartFrom = &branch
	started, err := r.service.AnswerConversationStart(ctx, answer)
	if err != nil {
		t.Fatal(err)
	}
	child, err := r.service.GetCollection(ctx, &pb.CollectionRequest{CollectionId: started.StartedCollectionId})
	if err != nil || len(child.Collection.Members) != 1 || child.Collection.Members[0].Spec.RepositoryId != added.Repository.Id {
		t.Fatalf("workspace: %v, %v", child, err)
	}
	_, brief := r.nextBrief(t)
	if !strings.Contains(brief, "Verify the release") {
		t.Fatal(brief)
	}
}

// Exercise the real artifact CLI and each agent's scoped endpoint. Neither
// side needs the owner's token or write access to a different workspace.
func TestPeerHandoffRoundTrip(t *testing.T) {
	for _, mode := range []string{"same", "new"} {
		t.Run(mode, func(t *testing.T) {
			r := newTestRunner(t)
			asker, native := r.open("Planner")
			env := agentEnv(t, native, asker.Id)
			out := r.cli(env, "", "conversation", "new", "--title", "Release", "--brief", "Verify the release", "--workspace", mode, "--no-wait")
			if out.code != 0 {
				t.Fatal(out.err)
			}
			id := r.pendingStart(asker.Id).RequestId
			started, err := r.service.AnswerConversationStart(t.Context(), &pb.AnswerConversationStartRequest{RequestId: id, Decision: "start"})
			if err != nil {
				t.Fatal(err)
			}
			peer, brief := r.nextBrief(t)
			remote := agentEnv(t, peer, started.StartedSessionId)
			a, b := asker.CollectionId, started.StartedCollectionId
			if (a == b) != (mode == "same") {
				t.Fatalf("workspaces %q, %q", a, b)
			}
			var reply strings.Builder
			c := cli{stdout: &reply}
			if err := c.startOutcome(started); err != nil {
				t.Fatal(err)
			}
			starter, worker := "From starter "+id, "From peer "+id
			for _, side := range []struct{ text, own, other, workspace string }{{brief, worker, starter, a}, {reply.String(), starter, worker, b}} {
				for _, want := range []string{"--title \"" + side.own + "\"", side.other, "lazybox artifact list --collection " + side.workspace, "lazybox artifact get --collection " + side.workspace + " --title \"" + side.other + "\"", "Depends on", "Outcome", "do not wake", "recheck affected work", "unverified"} {
					if !strings.Contains(side.text, want) {
						t.Fatalf("missing %q in %s", want, side.text)
					}
				}
			}
			exchange := func(sender, reader, source, destination, title, question string) {
				t.Helper()
				var buf strings.Builder
				if err := artifactVerb(t.Context(), sender, []string{"put", "-", "--collection", source, "--title", title, "--kind", "notes", "--format", "markdown"}, strings.NewReader(question), &buf, &buf); err != nil {
					t.Fatal(err)
				}
				buf.Reset()
				if err := artifactVerb(t.Context(), reader, []string{"list", "--collection", source}, strings.NewReader(""), &buf, &buf); err != nil {
					t.Fatal(err)
				}
				var content, receipt strings.Builder
				if err := artifactVerb(t.Context(), reader, []string{"get", "--collection", source, "--title", title}, strings.NewReader(""), &content, &receipt); err != nil || strings.TrimSpace(content.String()) != question || !strings.Contains(receipt.String(), "@1") {
					t.Fatalf("direct handoff: %v %q %q", err, content.String(), receipt.String())
				}
				for _, line := range strings.Split(buf.String(), "\n") {
					if !strings.HasSuffix(line, "\t"+title) {
						continue
					}
					key, _, _ := strings.Cut(line, "\t")
					buf.Reset()
					if err := artifactVerb(t.Context(), reader, []string{"get", key, "--collection", destination}, strings.NewReader(""), &buf, &buf); err != nil || strings.TrimSpace(buf.String()) != question {
						t.Fatalf("read %q: %v", buf.String(), err)
					}
					return
				}
				t.Fatalf("no note for %s", title)
			}
			exchange(env["LAZYBOX_V2_ENDPOINT"], remote["LAZYBOX_V2_ENDPOINT"], a, b, starter, "Which release passed?")
			exchange(remote["LAZYBOX_V2_ENDPOINT"], env["LAZYBOX_V2_ENDPOINT"], b, a, worker, "Release 2 passed.")
		})
	}
}

func TestFullAccessStartsConversationWithoutApproval(t *testing.T) {
	r := newTestRunner(t)
	opened, err := r.service.OpenSession(t.Context(), &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: r.collection.Id, Options: &pb.RunnerOptions{Permission: "yolo", NoRotation: true}})
	if err != nil {
		t.Fatal(err)
	}
	id := opened.Session.Id
	env := agentEnv(t, <-r.provider.opened, id)
	out := r.cli(env, "", "conversation", "new", "--title", "Review · Roadmap", "--brief", "Review the roadmap", "--no-wait")
	if out.code != 0 || !strings.Contains(out.stdout, "Started Review · Roadmap (conversation ") || !strings.Contains(out.stdout, "From starter ") || strings.Contains(out.stdout, "approved") || r.pendingStart(id) != nil {
		t.Fatalf("expected direct handoff: %+v", out)
	}
	listed := r.cli(env, "", "conversation", "peers")
	if listed.code != 0 || !strings.Contains(listed.stdout, "Review · Roadmap") {
		t.Fatalf("listing: %+v", listed)
	}
	follow := r.cli(env, "", "conversation", "ask", "--no-wait", strings.Fields(listed.stdout)[0], "Send all findings")
	if follow.code != 0 || !strings.Contains(follow.stdout, "Sent follow-up") || strings.Contains(follow.stdout, "Asked the person") || r.pendingStart(id) != nil {
		t.Fatalf("review follow-up should be direct: %+v", follow)
	}
	history, err := r.service.ListHistory(t.Context(), &pb.ListHistoryRequest{CollectionId: &r.collection.Id})
	if err != nil {
		t.Fatal(err)
	}
	for _, peer := range history.Sessions {
		if peer.Title == "Review · Roadmap" {
			if peer.GetLineage().GetRole() != "review-peer" || peer.Lineage.ParentConversationId != opened.Session.ConversationId || peer.Purpose == "reviewer" {
				t.Fatalf("unexpected review peer: %v", peer)
			}
			return
		}
	}
	t.Fatal("review peer missing from workspace history")
}
