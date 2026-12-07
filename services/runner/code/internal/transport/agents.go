package transport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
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

// The read-only projection of legacy mission records (missions.go).

func wireLease(state *work.State, l *work.Lease) *pb.MissionLease {
	out := &pb.MissionLease{Id: l.Lease, TaskId: l.Task, Path: l.Path, Mode: l.Mode, HolderConversationId: l.Holder.Conversation, ClaimedAtUnixMillis: millis(l.Claimed), ExpiresAtUnixMillis: millis(l.Expires()), Reason: l.Reason}
	if t := state.Task(l.Task); t != nil {
		out.TaskTitle = t.Title
	}
	return out
}

func wirePlan(p *work.Plan) *pb.MissionPlan {
	out := &pb.MissionPlan{IntegrationCheck: p.IntegrationCheck, Id: p.Plan, GrantId: p.Grant, Summary: p.Summary, TotalUsd: p.TotalUSD(), State: p.State, CapUsd: p.CapUSD, Note: p.Note, ProposedAtUnixMillis: millis(p.Proposed), DecidedAtUnixMillis: millis(p.Decided), ConversationId: p.ProposedBy.Conversation, ProposedBy: p.ProposedBy.Kind}
	for _, m := range p.Baseline {
		out.Baseline = append(out.Baseline, &pb.PlanBaselineMember{Name: m.Name, RepositoryId: m.Repository, Commit: m.Commit})
	}
	if c := p.Contract; c != nil {
		out.Contract = &pb.PlanContract{ArtifactId: c.Artifact, Title: c.Title, Version: c.Version, CollectionId: c.Workspace, Digest: c.Digest, AcceptanceCriteria: c.Criteria}
	}
	for _, t := range p.Tasks {
		out.Tasks = append(out.Tasks, &pb.PlanTask{Key: t.Key, Title: t.Title, Brief: t.Brief, Role: t.Role, ProfileId: t.Profile, Permission: t.Permission, Workspace: t.Workspace, Paths: t.Paths, EstimateUsd: t.EstimateUSD, After: t.After, TaskId: p.Created[t.Key]})
	}
	for _, o := range p.Overlaps() {
		out.Overlaps = append(out.Overlaps, &pb.PlanOverlap{Path: o.Path, Keys: o.Keys})
	}
	return out
}

func wireCeiling(c work.Ceiling) *pb.OrchestratorCeiling {
	return &pb.OrchestratorCeiling{Permission: c.Permission, ProfileIds: c.Profiles, MaxChildren: uint32(c.MaxChildren), Depth: uint32(c.Depth), BudgetUsd: c.BudgetUSD, PlanRequired: c.PlanRequired, ReviewLimit: uint32(c.ReviewLimit)}
}

func wireGrant(state *work.State, g *work.Grant, session string) *pb.MissionGrant {
	if g == nil {
		return nil
	}
	children := 0
	for _, t := range state.Tasks {
		for _, a := range t.Attempts {
			if a.Grant == g.Grant {
				children++
			}
		}
	}
	return &pb.MissionGrant{Id: g.Grant, ConversationId: g.Holder, SessionId: firstNonEmpty(session, g.Session), Title: g.Title, ParentGrantId: g.Parent, Ceiling: wireCeiling(g.Ceiling), Scopes: g.Scopes,
		IssuedAtUnixMillis: millis(g.Issued), RevokedAtUnixMillis: millis(g.RevokedAt), RevokeReason: g.Reason, IssuedBy: g.IssuedBy.Kind, RevokedBy: g.RevokedBy.Kind,
		Live: state.Live(g), LiveChildren: uint32(state.LiveChildren(g.Grant)), Children: uint32(children),
		BudgetState: state.BudgetState(g.Grant)}
}

// sessionLineage is where a conversation sits under another, for the app.
func (s *Service) sessionLineage(ctx context.Context, e *runner.Execution) *pb.SessionLineage {
	l, ok := s.Bench.LineageOf(ctx, e)
	if !ok {
		return nil
	}
	return &pb.SessionLineage{ParentConversationId: l.Parent, ParentTitle: l.ParentTitle, Role: l.Role}
}

// capSuffix is " ($20.00 cap)" from a plan decision or a budget event.
func capSuffix(e work.Event) string {
	var p struct {
		CapUSD float64 `json:"cap_usd"`
	}
	_ = json.Unmarshal(e.Payload, &p)
	if p.CapUSD <= 0 {
		return ""
	}
	return fmt.Sprintf(" ($%.2f cap)", p.CapUSD)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
