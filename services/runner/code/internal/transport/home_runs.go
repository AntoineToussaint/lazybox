package transport

import (
	"context"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// ReportHomeRun tells a conversation that a command the person ran from a
// "Run in … home" button ended, as a message Lazybox wrote (runner/home_run.go).
// Owner only: neither an agent nor a paired phone runs the person's terminal.
func (s *Service) ReportHomeRun(ctx context.Context, r *pb.ReportHomeRunRequest) (*pb.HomeRunReport, error) {
	e, err := s.Bench.Get(r.SessionId)
	if err != nil {
		return nil, rpcError(err)
	}
	delivery, err := s.Bench.ReportHomeRun(ctx, e, runner.HomeRun{Operation: r.OperationId, Command: r.Command, ExitCode: r.ExitCode, Place: r.Place, Output: r.Output})
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.HomeRunReport{Delivery: delivery}, nil
}
