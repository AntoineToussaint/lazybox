package transport

import (
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc"
)

// Owner only. The stream is never journaled or resumed.
func (s *Service) SecondOpinion(r *pb.SecondOpinionRequest, stream grpc.ServerStreamingServer[pb.SecondOpinionResponse]) error {
	err := s.Bench.SecondOpinion(stream.Context(), r.SessionId, r.ProfileId, r.Model, r.Question, r.Excerpt, func(text string) error { return stream.Send(&pb.SecondOpinionResponse{Delta: text}) })
	if err != nil {
		return rpcError(err)
	}
	return nil
}
