package transport

import (
	"context"
	"errors"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

func (s *Service) GetLinearConnection(context.Context, *pb.GetLinearConnectionRequest) (*pb.LinearConnection, error) {
	return s.Bench.Linear.Status(), nil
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

// The caller cannot choose a workspace, issue or team.
func (s *Service) ReadLinearOrigin(ctx context.Context, r *pb.ReadLinearOriginRequest) (*pb.LinearOriginPage, error) {
	workspace, err := s.Bench.SessionWorkspace(r.SessionId)
	if err != nil {
		return nil, rpcError(err)
	}
	store, err := s.collectionStore()
	if err != nil {
		return nil, err
	}
	c, err := store.Get(workspace)
	if err != nil {
		return nil, rpcError(err)
	}
	if c.Origin == nil || c.Origin.Provider != "linear" {
		return nil, grpcError(codes.FailedPrecondition, errors.New("this workspace has no linked Linear issue"))
	}
	page, err := s.Bench.Linear.ReadOrigin(ctx, c.Origin.Key, r.Cursor)
	return page, rpcError(err)
}
