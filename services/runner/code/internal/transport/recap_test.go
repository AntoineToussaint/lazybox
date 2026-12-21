package transport

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func TestRecapConversation(t *testing.T) {
	s, ws, a, id := lessonFixtureAt(t, "yolo")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := s.RecapConversation(ctx, &pb.RecapConversationRequest{SessionId: id}); err == nil {
		t.Fatal("recap without approval")
	}
	approveWorkflow(t, s, "catch-me-up", power.GrantRecap)
	if _, err := s.RecapConversation(ctx, &pb.RecapConversationRequest{}); err == nil {
		t.Fatal("empty session included the workspace")
	}
	put := func(key, session, content string) string {
		t.Helper()
		doc, err := s.Bench.Artifacts.Put(ws.Id, artifacts.Put{ID: key, Title: "Findings", Kind: "report", Format: "markdown", Content: content, Author: artifacts.Author{Kind: "agent", SessionID: session}, Source: artifacts.Source{Kind: "agent", SessionID: session}})
		if err != nil {
			t.Fatal(err)
		}
		return doc.ID
	}
	put("", "elsewhere", "unrelated")
	put(put("", id, "original"), "elsewhere", "unrelated later revision")
	doc := put("", id, "gate failed")
	type outcome struct {
		recap *pb.ConversationRecap
		err   error
	}
	run := func(known, want, reply string, revoke bool) outcome {
		t.Helper()
		result := make(chan outcome, 1)
		go func() {
			r, err := s.RecapConversation(ctx, &pb.RecapConversationRequest{SessionId: id, KnownRevision: known, Rate: 1})
			result <- outcome{r, err}
		}()
		select {
		case r := <-result:
			t.Fatalf("missing analysis: %+v", r)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case assistant := <-a.opened:
			o := assistant.Open
			if o.Permission != "read-only" || o.Purpose != agent.Summary || o.Profile != "claude-default" || !strings.Contains(o.Context, "repository gate") || !strings.Contains(o.Context, want) || strings.Contains(o.Context, "unrelated") {
				t.Fatalf("wrong evidence or assistant: %s", o.Context)
			}
			select {
			case <-assistant.Applied:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if revoke {
				if _, err := s.SetExtensionEnabled(ctx, &pb.SetExtensionEnabledRequest{Id: "catch-me-up", Enabled: false}); err != nil {
					t.Fatal(err)
				}
			}
			assistant.Events <- agent.Event{Type: "message_delta", Text: reply}
			assistant.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
		}
		return <-result
	}
	const reply = `{"short":"Check failed.","medium":"The repository gate failed.","long":"You asked for verification. The repository gate failed."}`
	first := run("", "gate failed", reply, false)
	if first.err != nil || first.recap.Revision == "" || first.recap.Short != "Check failed." || first.recap.Medium == "" || first.recap.Long == "" {
		t.Fatalf("first: %+v %v", first.recap, first.err)
	}
	rev := first.recap.Revision
	cached, err := s.RecapConversation(ctx, &pb.RecapConversationRequest{SessionId: id, KnownRevision: rev, Rate: 1})
	if err != nil || cached.Revision != rev || cached.Short != "" {
		t.Fatalf("unchanged: %+v %v", cached, err)
	}
	put(doc, id, "gate passed")
	for _, bad := range []string{"not JSON", `{"short":"incomplete"}`, strings.Replace(reply, "Check failed.", strings.Repeat("word ", 80), 1)} {
		if run(rev, "gate passed", bad, false).err == nil {
			t.Fatal("accepted invalid recap")
		}
	}
	if run(rev, "gate passed", reply, true).err == nil {
		t.Fatal("played after disabling")
	}
}
