package transport

import (
	"context"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Over the wire: a switch while a sub-agent runs is refused with a precondition
// naming it, and stop_subagents is the person's confirmation that lets it go
// ahead.
func TestSwitchSubscriptionAsksBeforeStoppingSubagents(t *testing.T) {
	service, _ := collectionService(t)
	b := service.Bench
	adapter := twoSubscriptions(t, b)
	ctx := context.Background()
	opened, err := service.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "a", Cwd: t.TempDir(), Options: &pb.RunnerOptions{NoRotation: true}})
	if err != nil {
		t.Fatal(err)
	}
	id := opened.Session.Id
	first := <-adapter.opened
	first.Events <- agent.Event{Type: "agent_status", AgentID: "worker-1", ParentAgentID: "root", Status: "running", Name: "Port the tests"}
	e, err := b.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	until(t, "sub-agent not observed", func() bool { return len(e.Engine.Snapshot().Agents) > 1 })
	_, err = service.SwitchSubscription(ctx, &pb.SwitchSubscriptionRequest{SessionId: id, ProfileId: "b"})
	if status.Code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "Port the tests") || len(adapter.opened) != 0 || first.stopped.Load() {
		t.Fatalf("switch did not ask before stopping the sub-agent: %v", err)
	}
	if _, err = service.SwitchSubscription(ctx, &pb.SwitchSubscriptionRequest{SessionId: id, ProfileId: "b", StopSubagents: true}); err != nil {
		t.Fatal(err)
	}
	second := <-adapter.opened
	if !first.stopped.Load() || second.Open.Profile != "b" {
		t.Fatal("confirmed switch did not move to b")
	}
}
