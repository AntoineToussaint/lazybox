package transport

import (
	"context"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"path/filepath"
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
	run := func(known, want, reply, attitude string, revoke bool) outcome {
		t.Helper()
		result := make(chan outcome, 1)
		go func() {
			r, err := s.RecapConversation(ctx, &pb.RecapConversationRequest{SessionId: id, KnownRevision: known, Rate: 1, Attitude: attitude})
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
			case op := <-assistant.Applied:
				if attitude != "" && (!strings.Contains(op.Text, "deadpan") || !strings.Contains(op.Text, "Never invent success") || strings.Contains(o.Context, "deadpan")) {
					t.Fatalf("style leaked into evidence or displaced the recap rules: %q", op.Text)
				}
				if strings.Contains(op.Text, `"closing" (required)`) != (attitude != "") {
					t.Fatalf("wrong narrator instructions: %q", op.Text)
				}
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
	first := run("", "gate failed", reply, "", false)
	if first.err != nil || first.recap.Revision == "" || first.recap.Short != "Check failed." || first.recap.Medium == "" || first.recap.Long == "" {
		t.Fatalf("first: %+v %v", first.recap, first.err)
	}
	rev := first.recap.Revision
	cached, err := s.RecapConversation(ctx, &pb.RecapConversationRequest{SessionId: id, KnownRevision: rev, Rate: 1})
	if err != nil || cached.Revision != rev || cached.Short != "" {
		t.Fatalf("unchanged: %+v %v", cached, err)
	}
	const style = "deadpan with a single dry aside"
	if run(rev, "gate failed", reply, style, false).err == nil {
		t.Fatal("accepted a neutral reply without the requested character line")
	}
	const closing = "A triumph of quality control."
	withClosing := strings.TrimSuffix(reply, "}") + `,"closing":"` + closing + `"}`
	for _, bad := range []string{
		strings.Replace(withClosing, closing, "  ", 1),
		strings.Replace(withClosing, "Check failed.", "", 1),
		strings.Replace(withClosing, "Check failed.", closing, 1),
		strings.Replace(withClosing, closing, strings.Repeat("word ", 34), 1),
	} {
		if run(rev, "gate failed", bad, style, false).err == nil {
			t.Fatal("accepted missing summary or invalid closing")
		}
	}
	repeated := strings.Replace(withClosing, "The repository gate failed.", "The repository gate failed. "+closing, 1)
	styled := run(rev, "gate failed", repeated, style, false)
	if styled.err != nil || styled.recap.Revision == rev {
		t.Fatalf("style did not refresh the scripts: %+v", styled)
	}
	for _, script := range []string{styled.recap.Short, styled.recap.Medium, styled.recap.Long} {
		if !strings.HasSuffix(script, " "+closing) || strings.Count(script, closing) != 1 {
			t.Fatalf("missing or repeated character line: %q", script)
		}
	}
	styledRev := styled.recap.Revision
	cached, err = s.RecapConversation(ctx, &pb.RecapConversationRequest{SessionId: id, KnownRevision: styledRev, Rate: 1, Attitude: " " + style + " "})
	if err != nil || cached.Revision != styledRev || cached.Short != "" {
		t.Fatalf("unchanged style: %+v %v", cached, err)
	}
	neutral := run(styledRev, "gate failed", withClosing, "", false)
	if neutral.err != nil || neutral.recap.Revision != rev || neutral.recap.Short != first.recap.Short {
		t.Fatalf("neutral revision not restored: %+v", neutral)
	}
	if _, err := s.RecapConversation(ctx, &pb.RecapConversationRequest{SessionId: id, KnownRevision: rev, Attitude: strings.Repeat("é", 241)}); err == nil {
		t.Fatal("accepted oversized attitude")
	}
	put(doc, id, "gate passed")
	for _, bad := range []string{"not JSON", `{"short":"incomplete"}`, strings.Replace(reply, "Check failed.", strings.Repeat("word ", 80), 1)} {
		if run(rev, "gate passed", bad, "", false).err == nil {
			t.Fatal("accepted invalid recap")
		}
	}
	if run(rev, "gate passed", reply, "", true).err == nil {
		t.Fatal("played after disabling")
	}
}

func TestRecapConversationFollowsSwitchAndRejectsReplacedRoutes(t *testing.T) {
	s, _ := collectionService(t)
	b := s.Bench
	adapter := twoSubscriptions(t, b)
	approveWorkflow(t, s, "catch-me-up", power.GrantRecap)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b.Config.Gateways = []runner.Gateway{{Provider: "codex", Gateway: agent.Gateway{ID: "private", URL: "https://original.invalid"}}}
	r, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "a", Cwd: t.TempDir(), Options: &pb.RunnerOptions{GatewayId: "private"}})
	if err != nil {
		t.Fatal(err)
	}
	id := r.Session.Id
	oneTurn(t, s, id, opened(t, adapter), "Check login", "Verified.")
	e, _ := b.Get(id)
	until(t, "turn not ended", func() bool { return !e.Engine.Snapshot().Busy })
	if _, err := s.SwitchSubscription(ctx, &pb.SwitchSubscriptionRequest{SessionId: id, ProfileId: "b"}); err != nil {
		t.Fatal(err)
	}
	opened(t, adapter)
	until(t, "switch not recorded", func() bool { return e.Engine.Snapshot().Profile == "b" })
	recap := func() <-chan error {
		done := make(chan error, 1)
		go func() {
			_, err := s.RecapConversation(ctx, &pb.RecapConversationRequest{SessionId: id})
			done <- err
		}()
		return done
	}
	done := recap()
	n := opened(t, adapter)
	if n.Open.Profile != "b" || n.Open.Gateway == nil || n.Open.Gateway.URL != "https://original.invalid" {
		t.Errorf("recap sent to %s via %v", n.Open.Profile, n.Open.Gateway)
	}
	delivered(t, n)
	n.Events <- agent.Event{Type: "message_delta", Text: `{"short":"Verified.","medium":"Verified.","long":"Verified."}`}
	n.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	reject := func(what string) {
		t.Helper()
		select {
		case err := <-recap():
			if err == nil || !strings.Contains(err.Error(), what) {
				t.Fatalf("expected %s rejection, got %v", what, err)
			}
		case <-adapter.opened:
			t.Errorf("sent evidence after %s changed", what)
		}
	}
	b.Config.Gateways[0].URL = "https://changed.invalid"
	reject("gateway")
	b.Config.Gateways[0].URL = "https://original.invalid"
	if err := accounts.RemoveProfile(b.Config.State, "b"); err != nil {
		t.Fatal(err)
	}
	if err := accounts.StoreProfile(b.Config.State, accounts.Profile{ID: "b", Provider: "codex", Isolation: "environment", Home: filepath.Join(b.Config.State, "accounts", "b", "codex"), EnvRefs: map[string]string{"MODEL_KEY": "OTHER_KEY"}}); err != nil {
		t.Fatal(err)
	}
	reject("account")
}
