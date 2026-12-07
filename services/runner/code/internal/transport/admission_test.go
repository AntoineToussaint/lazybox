package transport

import (
	"context"
	"testing"
	"time"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// A Runner full of slow calls says it is busy, rather than queueing every
// new one without end; its liveness check still answers at once, and a slot
// that frees up is taken.
func TestAFullRunnerSaysBusyAndStillAnswersLiveness(t *testing.T) {
	a := NewAdmission(1, 50*time.Millisecond)
	release := make(chan struct{})
	started := make(chan struct{})
	slow := func(ctx context.Context, req any) (any, error) { close(started); <-release; return "slow", nil }
	quick := func(ctx context.Context, req any) (any, error) { return "quick", nil }
	heavy := &grpc.UnaryServerInfo{FullMethod: pb.RunnerService_Info_FullMethodName}
	done := make(chan error, 1)
	go func() { _, err := a.Unary(context.Background(), nil, heavy, slow); done <- err }()
	<-started
	if _, err := a.Unary(context.Background(), nil, heavy, quick); status.Code(err) != codes.Unavailable {
		t.Fatalf("a call to a full Runner: %v", err)
	}
	version := &grpc.UnaryServerInfo{FullMethod: pb.RunnerService_Version_FullMethodName}
	if got, err := a.Unary(context.Background(), nil, version, quick); err != nil || got != "quick" {
		t.Fatalf("liveness waited for a slot: %v %v", got, err)
	}
	health := &grpc.UnaryServerInfo{FullMethod: "/grpc.health.v1.Health/Check"}
	if _, err := a.Unary(context.Background(), nil, health, quick); err != nil {
		t.Fatalf("the health check waited for a slot: %v", err)
	}
	for _, long := range []string{pb.RunnerService_WaitCommand_FullMethodName, pb.RunnerService_WaitAgents_FullMethodName, pb.RunnerService_FollowPipe_FullMethodName} {
		if _, err := a.Unary(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: long}, quick); err != nil {
			t.Fatalf("a long poll (%s) took a slot: %v", long, err)
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got, err := a.Unary(context.Background(), nil, heavy, quick); err != nil || got != "quick" {
		t.Fatalf("a freed slot was not taken: %v %v", got, err)
	}
}
