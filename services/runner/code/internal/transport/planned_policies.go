package transport

import (
	"context"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

// ListMissionPolicies is the owner's alone (on no agent, terminal or device
// allowlist). The policies folder is read on every call, so an installed or
// edited file shows at the next list; an invalid one is listed with its reason.
func (s *Service) ListMissionPolicies(context.Context, *pb.ListMissionPoliciesRequest) (*pb.MissionPolicyFolder, error) {
	dir := s.Bench.Config.MissionPolicyDirectory
	all, err := missionv2.ListPolicies(dir)
	if err != nil {
		return nil, grpcError(codes.Internal, err)
	}
	out := &pb.MissionPolicyFolder{Directory: dir}
	for _, p := range all {
		out.Policies = append(out.Policies, &pb.MissionPolicy{File: p.File, Builtin: p.Builtin, Id: p.ID, Name: p.Name, Description: p.Description, Digest: p.Digest, Version: p.Version, Roles: p.Roles, Content: p.Content, Error: p.Error})
	}
	return out, nil
}
