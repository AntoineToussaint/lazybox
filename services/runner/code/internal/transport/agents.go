package transport

import (
	"context"
	"errors"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

// The legacy Orchestrator verbs (`lazybox agents …`, leases, ProposePlan)
// are retired: planned missions replace them (MISSIONS.md). The RPCs stay in
// the contract, deprecated, until a separate contract decision removes them
// (DECISIONS.md), and every call is refused with that reason.

// errLegacyRetired refuses every mutating legacy mission or orchestration call.
var errLegacyRetired = errors.New("legacy missions and orchestration are retired; use planned missions (lazybox mission pilot, MISSIONS.md)")

func legacyRetired() error { return grpcError(codes.FailedPrecondition, errLegacyRetired) }

// agentError says why a conversation start was refused, in words an agent acts on.
func agentError(err error) error {
	if err == nil {
		return nil
	}
	return workError(err)
}

func (s *Service) SpawnAgent(context.Context, *pb.SpawnAgentRequest) (*pb.AgentLineage, error) {
	return nil, legacyRetired()
}
func (s *Service) ListAgentLineage(context.Context, *pb.AgentLineageRequest) (*pb.AgentLineage, error) {
	return nil, legacyRetired()
}
func (s *Service) SendAgentMessage(context.Context, *pb.SendAgentMessageRequest) (*pb.AgentMessageReceipt, error) {
	return nil, legacyRetired()
}
func (s *Service) WaitAgents(context.Context, *pb.WaitAgentsRequest) (*pb.AgentLineage, error) {
	return nil, legacyRetired()
}
func (s *Service) StopChildAgent(context.Context, *pb.StopChildAgentRequest) (*pb.AgentLineage, error) {
	return nil, legacyRetired()
}
func (s *Service) ProposePlan(context.Context, *pb.ProposePlanRequest) (*pb.MissionPlan, error) {
	return nil, legacyRetired()
}
func (s *Service) ReportAgentTask(context.Context, *pb.ReportAgentTaskRequest) (*pb.AgentLineage, error) {
	return nil, legacyRetired()
}
func (s *Service) ClaimLease(context.Context, *pb.ClaimLeaseRequest) (*pb.MissionLeases, error) {
	return nil, legacyRetired()
}
func (s *Service) ReleaseLease(context.Context, *pb.ReleaseLeaseRequest) (*pb.MissionLeases, error) {
	return nil, legacyRetired()
}

// ListLeases has nothing to list: no lease can be claimed any more.
func (s *Service) ListLeases(context.Context, *pb.LeasesRequest) (*pb.MissionLeases, error) {
	return &pb.MissionLeases{}, nil
}
func (s *Service) AgentMissionBoard(context.Context, *pb.AgentMissionBoardRequest) (*pb.AgentMissionBoardResponse, error) {
	return nil, legacyRetired()
}
func (s *Service) GetOrchestrationProcess(context.Context, *pb.OrchestrationProcessRequest) (*pb.OrchestrationProcess, error) {
	return nil, legacyRetired()
}
func (s *Service) ExplainOrchestrationProcess(context.Context, *pb.ExplainOrchestrationProcessRequest) (*pb.OrchestrationProcessExplanation, error) {
	return nil, legacyRetired()
}

// sessionLineage is where a conversation sits under another, for the app.
func (s *Service) sessionLineage(ctx context.Context, e *runner.Execution) *pb.SessionLineage {
	l, ok := s.Bench.LineageOf(ctx, e)
	if !ok {
		return nil
	}
	return &pb.SessionLineage{ParentConversationId: l.Parent, ParentTitle: l.ParentTitle, Role: l.Role}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
