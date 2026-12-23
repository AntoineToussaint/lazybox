package transport

import (
	"context"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func (s *Service) GetLinearConnection(context.Context, *pb.GetLinearConnectionRequest) (*pb.LinearConnection, error) {
	return &pb.LinearConnection{Workspace: s.Bench.Linear.Workspace()}, nil
}

func (s *Service) ConnectLinear(ctx context.Context, r *pb.ConnectLinearRequest) (*pb.LinearConnection, error) {
	if err := s.Bench.Linear.Connect(ctx, r.Token); err != nil {
		return nil, rpcError(err)
	}
	return s.GetLinearConnection(ctx, &pb.GetLinearConnectionRequest{})
}

func (s *Service) DisconnectLinear(ctx context.Context, r *pb.GetLinearConnectionRequest) (*pb.LinearConnection, error) {
	if err := s.Bench.Linear.Disconnect(); err != nil {
		return nil, rpcError(err)
	}
	return s.GetLinearConnection(ctx, r)
}
