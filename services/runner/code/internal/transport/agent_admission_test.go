package transport

import (
	"context"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestAgentCapacityReportsUsageWithoutClaimingRunnerClosed(t *testing.T) {
	b, err := runner.New(runner.Config{State: t.TempDir(), MaxLiveAgents: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	b.Adapters["codex"] = &agenttest.Adapter{}
	s := &Service{Bench: b}
	request := &pb.OpenSessionRequest{ProfileId: "codex-default", EmptyWorkspace: true}
	first, err := s.OpenSession(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.OpenSession(context.Background(), request)
	if status.Code(err) != codes.ResourceExhausted || !strings.Contains(err.Error(), "1 live, 0 starting; limit 1") || !strings.Contains(err.Error(), "maxLiveAgents") || strings.Contains(err.Error(), "closed") {
		t.Fatalf("capacity did not explain the actual limit and remedy: %v", err)
	}
	e, err := b.Get(first.Session.Id)
	if err != nil || e.Engine.Snapshot().Closed {
		t.Fatal("rejection disturbed the source conversation", err)
	}
	if err = b.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = s.OpenSession(context.Background(), request)
	if status.Code(err) != codes.Unavailable || !strings.Contains(err.Error(), "shutting down") {
		t.Fatalf("shutdown was confused with capacity: %v", err)
	}
}
