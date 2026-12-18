package transport

import (
	"context"

	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

func pilotError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, missionv2.ErrConflict):
		return grpcError(codes.Aborted, err)
	case errors.Is(err, os.ErrNotExist):
		return grpcError(codes.NotFound, err)
	default:
		return grpcError(codes.FailedPrecondition, err)
	}
}

func (s *Service) pilot(id string) (missionv2.State, error) {
	if s.Bench.Planned == nil {
		return missionv2.State{}, errors.New("planned missions unavailable")
	}
	return s.Bench.Planned.Get(id)
}
func pilotActor(ctx context.Context, st missionv2.State, roles ...string) (string, error) {
	id := callerSession(ctx)
	if id == "" {
		return "owner", nil
	}
	if role := st.ActiveRole(id); role != "" && slices.Contains(roles, role) {
		return id, nil
	}
	return "", grpcError(codes.PermissionDenied, errors.New("this execution has no authority for that mission operation"))
}
func wirePin(p *missionv2.Pin) *pb.PinnedMissionPlan {
	if p == nil {
		return nil
	}
	return &pb.PinnedMissionPlan{WorkspaceId: p.Workspace, ArtifactId: p.Artifact, Version: p.Version, Digest: p.Digest, Content: p.Content}
}
func wireMembers(members []missionv2.Member) []*pb.PlannedMember {
	var out []*pb.PlannedMember
	for _, m := range members {
		out = append(out, &pb.PlannedMember{Key: m.Key, RepositoryId: m.Repository, Commit: m.Commit})
	}
	return out
}
func wirePlannedMission(st missionv2.State) *pb.PlannedMission {
	out := &pb.PlannedMission{Id: st.ID, Title: st.Title, Goal: st.Goal, Generation: st.Generation, CoordinatorWorkspace: st.Workspace, CoordinatorSession: st.Head, Status: st.Status, RequestKey: st.Key, ProposedPlan: wirePin(st.Proposed), ApprovedPlan: wirePin(st.Approved), SpendCapMicrousd: st.SpendCap, Baseline: wireMembers(st.Baseline)}
	out.BlockedActions = st.StartBlocks()
	if st.Held && st.Tick != nil && st.Tick.Action == "escalate" {
		out.Detail = st.Tick.Text
	}
	if st.RecoveryDetail != "" {
		out.Detail = st.RecoveryDetail
	}
	if st.Status == "approved" && !st.Held && st.Approved != nil {
		if plan, err := st.ActivePlan(); err == nil {
			for _, task := range plan.Tasks {
				attempt := st.CurrentAttempt(task.ID)
				if attempt == nil || attempt.Status != "done" {
					out.BlockedActions["candidate"] = "Accept the output of " + task.Title + " first"
				}
				if attempt != nil && attempt.Status == "reported" {
					if err := criteriaPassed(st, attempt.ID, attempt.OutputDigest(), task.DoneWhen, true, "sign-off"); err != nil {
						out.BlockedActions["finish/"+task.ID] = err.Error()
					} else if err := criteriaPassed(st, attempt.ID, attempt.OutputDigest(), task.DoneWhen, true, ""); err != nil {
						out.BlockedActions["note/"+task.ID] = err.Error()
					}
				}
			}
			if c := st.Candidate; c != nil && c.Status == "ready" {
				if err := deliveryReviewReady(st); err != nil {
					out.BlockedActions["delivery-review"] = err.Error()
					out.BlockedActions["delivery"] = err.Error()
				} else if err := criteriaPassed(st, c.ID, c.Digest, plan.DoneWhen, true, "sign-off"); err != nil {
					out.BlockedActions["delivery"] = err.Error()
				} else if err := criteriaPassed(st, c.ID, c.Digest, plan.DoneWhen, true, ""); err != nil {
					out.BlockedActions["delivery-note"] = err.Error()
				}
			}
		}
	}
	out.AuditSources = wireMembers(st.AuditSources)
	out.Deliverable = st.Deliverable
	if o := st.Origin; o != nil {
		out.Origin = &pb.Item{Ref: &pb.ItemRef{Provider: o.Provider, Key: o.Key}, Kind: o.Kind, Title: o.Title, Url: o.URL, ClosingReference: o.ClosingReference}
	}
	if c := st.Candidate; c != nil {
		for _, p := range c.Pulls {
			out.Pulls = append(out.Pulls, &pb.PlannedPull{Member: p.Member, Head: p.Head, Repository: p.Repository, Branch: p.Branch, Url: p.URL, Number: p.Number, Checks: p.Checks, DeliveryEvidence: p.DeliveryEvidence})
		}
	}
	out.PolicyDigest = st.PolicyPin.Digest
	out.PolicyContent = st.PolicyPin.Content
	fillPlannedDelivery(out, st)
	for t := range st.RevisionImpact(st.Proposed) {
		out.AffectedTasks = append(out.AffectedTasks, t)
	}
	slices.Sort(out.AffectedTasks)
	if r := st.CurrentRound(); r != nil {
		out.Council = wireSubject(st, *r)
		out.Council.Role = ""
		out.Council.State = st.CouncilState()
		if seats := st.Council(); len(seats) > 1 || r.Role != "" {
			for _, seat := range seats {
				state := seat.Outcome
				if !seat.Closed {
					state = "open"
				}
				out.Council.Seats = append(out.Council.Seats, &pb.MissionReviewSeat{Role: seat.Role, State: state})
			}
		}
	}
	for _, r := range st.Rounds {
		if r.Refused != nil {
			out.Detail = r.Concern
			for _, f := range r.Refused.Findings {
				out.Detail += "\n" + f.ID + " · " + f.Claim + " · " + strings.Join(f.Citations, ", ")
			}
		}
		if r.Review != nil {
			review := &pb.MissionReviewSubmission{MissionId: st.ID, Cycle: r.Cycle, Round: r.Number, Digest: r.Digest, Verdict: r.Review.Verdict, Criteria: r.Review.Criteria, Role: r.Role}
			for _, f := range r.Review.Findings {
				review.Findings = append(review.Findings, &pb.MissionReviewFinding{Id: f.ID, Severity: f.Severity, Class: f.Class, Claim: f.Claim, Citations: f.Citations, Proposal: f.Proposal, Role: r.Role})
			}
			out.Reviews = append(out.Reviews, review)
		}
		for id, resp := range r.Responses {
			out.Responses = append(out.Responses, &pb.MissionFindingResponse{MissionId: st.ID, Cycle: r.Cycle, Round: r.Number, FindingId: id, Decision: resp.Decision, Note: resp.Note, Task: resp.Task, Role: r.Role})
		}
	}
	return out
}

// The worker receives its own attempt and checks, with council deliberations
// restricted to their authorized readers.
func plannedParticipantView(st missionv2.State, execution string) *pb.PlannedMission {
	if execution == "" || execution == "owner" || execution == st.Head {
		return wirePlannedMission(st)
	}
	out := &pb.PlannedMission{Id: st.ID, Title: st.Title, Goal: st.Goal, Generation: st.Generation, Status: st.Status, Held: st.Held, AuditSources: wireMembers(st.AuditSources)}
	for _, a := range st.Attempts {
		if a.Execution != execution {
			continue
		}
		row := &pb.PlannedAttempt{Id: a.ID, TaskId: a.Task, SessionId: execution, WorkspaceId: a.Workspace, Status: a.Status, Inputs: wireMembers(a.Inputs), Outputs: wireMembers(a.Outputs), Dependencies: a.Dependencies}
		if a.Report != nil {
			row.Report = wireReport(*a.Report)
		}
		if len(a.Outputs) > 0 || a.Report != nil {
			row.ManifestDigest = a.OutputDigest()
		}
		out.Attempts = append(out.Attempts, row)
		for _, r := range st.Checks {
			if r.Subject == a.ID {
				out.Checks = append(out.Checks, wireCheck(r))
			}
		}
	}
	return out
}
func wireSubject(st missionv2.State, r missionv2.Round) *pb.MissionReviewSubject {
	pin := &r.Plan
	state := r.Outcome
	if state == "" {
		state = "open"
	}
	members := r.Members
	if len(st.AuditSources) > 0 {
		members = st.AuditSources
	}
	out := &pb.MissionReviewSubject{MissionId: st.ID, Goal: st.Goal, Phase: r.Phase, Digest: r.Digest, Plan: wirePin(pin), Cycle: r.Cycle, Round: r.Number, DeadlineUnixMillis: r.Deadline.UnixMilli(), State: state, Members: wireMembers(members), Role: r.Role}
	for _, p := range r.Reports {
		out.Reports = append(out.Reports, wireReport(p))
	}
	return out
}

func (s *Service) CreatePlannedMission(ctx context.Context, r *pb.CreatePlannedMissionRequest) (*pb.PlannedMission, error) {
	var members []missionv2.Start
	for _, m := range r.Members {
		repository := m.GetRepositoryId()
		if repository == "" && m.GetIdentity() != "" {
			// A repository chosen in the catalog, as New workspace chooses it:
			// added or cloned first, so a retry finds the same repository.
			id, err := s.Bench.CatalogRepository(ctx, m.GetIdentity())
			if err != nil {
				return nil, pilotError(err)
			}
			repository = id
		}
		members = append(members, missionv2.Start{Key: m.GetKey(), Repository: repository, Branch: m.GetBranch()})
	}
	var origin *sources.Origin
	if r.Origin != nil {
		item := r.Origin
		origin = &sources.Origin{Provider: item.GetRef().GetProvider(), Key: item.GetRef().GetKey(), Kind: item.Kind, Title: item.Title, URL: item.Url, ClosingReference: item.ClosingReference}
	}
	if r.SourceCollectionId != "" {
		if ws, err := s.Bench.Collections.Get(r.SourceCollectionId); err == nil && ws.Origin != nil {
			if origin != nil && !ws.Origin.Same(origin.Provider, origin.Key) {
				return nil, pilotError(errors.New("selected issue differs from baseline origin"))
			}
			origin = ws.Origin
		}
	}
	var gates []missionv2.DeliveryGate
	for _, g := range r.RequireMerged {
		gates = append(gates, missionv2.DeliveryGate{Member: g.GetMember(), ReleaseTag: g.GetReleaseTag(), Environment: g.GetEnvironment()})
	}
	st, err := s.Bench.CreatePlanned(ctx, r.RequestKey, missionv2.Creation{RequireMerged: gates, Members: members, Origin: origin, Deliverable: r.Deliverable, Supervised: r.Supervised == nil || *r.Supervised, MaxRunning: r.MaxRunningTasks, Title: r.Title, Goal: r.Goal, Source: r.SourceCollectionId, Profile: r.ProfileId, Model: r.Model, Permission: r.Permission, SpendCap: r.SpendCapMicrousd, DeliveryReview: r.DeliveryReview, ConsultantProfile: r.ConsultantProfileId, ConsultantModel: r.ConsultantModel, PolicyDigest: r.PolicyDigest})
	if err != nil {
		return nil, pilotError(err)
	}
	return wirePlannedMission(st), nil
}
func (s *Service) GetPlannedMission(ctx context.Context, r *pb.GetPlannedMissionRequest) (*pb.PlannedMission, error) {
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	if _, err = pilotActor(ctx, st, "head", "worker"); err != nil {
		return nil, err
	}
	return plannedParticipantView(st, callerSession(ctx)), nil
}
func (s *Service) ListPlannedMissions(context.Context, *pb.ListPlannedMissionsRequest) (*pb.ListPlannedMissionsResponse, error) {
	out := &pb.ListPlannedMissionsResponse{}
	if s.Bench.Planned != nil {
		for _, st := range s.Bench.Planned.List() {
			view := wirePlannedMission(st)
			if !st.Held && st.Status != "accepted" && st.Status != "cancelled" {
				if reason := s.Bench.MissionAttention(st); reason != "" {
					view.BlockedActions["attention"] = reason
				}
			}
			out.Missions = append(out.Missions, view)
		}
	}
	return out, nil
}
func (s *Service) AttachMissionPlan(ctx context.Context, r *pb.AttachMissionPlanRequest) (*pb.PlannedMission, error) {
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	actor, err := pilotActor(ctx, st, "head")
	if err != nil {
		return nil, err
	}
	st, err = s.Bench.Planned.Change(st.ID, actor, r.OperationId, r, func(st missionv2.State) (missionv2.Event, error) {
		if !st.Current(r.ExpectedGeneration) || st.Held || (st.Status != "planning" && st.Status != "awaiting-approval" && st.Status != "approved") {
			return missionv2.Event{}, missionv2.ErrConflict
		}
		if r.Version == 0 {
			return missionv2.Event{}, errors.New("attach requires an exact artifact version")
		}
		doc, err := s.Bench.Artifacts.Get(st.Workspace, r.ArtifactId, r.Version)
		if err != nil {
			return missionv2.Event{}, err
		}
		if doc.Kind != "plan" || doc.Format != "json" {
			return missionv2.Event{}, errors.New("expected a structured mission plan")
		}
		p, err := missionv2.ParsePlan(doc.Content)
		if err != nil {
			return missionv2.Event{}, err
		}
		var members []string
		for _, m := range st.Baseline {
			members = append(members, m.Key)
		}
		if err = p.ActivateDelivery(members, st.DeliveryReview, st.Deliverable); err != nil {
			return missionv2.Event{}, err
		}
		for _, gate := range st.RequireMerged {
			if !slices.Contains(p.RequireMerged, gate) {
				return missionv2.Event{}, fmt.Errorf("plan must preserve the requested merge and delivery checks for %s", gate.Member)
			}
		}
		pin := &missionv2.Pin{Workspace: st.Workspace, Artifact: doc.ID, Version: r.Version, Content: doc.Content, Digest: missionv2.Digest(doc.Content)}
		e := missionv2.Event{Type: "plan.proposed", Plan: pin}
		if st.ConsultantProfile != "" {
			if st.CouncilOpen() {
				return e, errors.New("current review round is still open")
			}
			// A head revision continues the plan cycle; only the person opens another.
			if cycle, number, ok := st.NextRound("plan"); ok {
				e.SetCouncil(st.NewCouncil("plan", pin.Digest, pin, st.Baseline, cycle, number))
			}
		}
		return e, nil
	})
	if err != nil {
		return nil, pilotError(err)
	}
	s.Bench.SchedulePlanned(st.ID)
	if err = s.Bench.PreparePlanned(ctx, st.ID); err != nil {
		return nil, pilotError(err)
	}
	return wirePlannedMission(st), nil
}
func (s *Service) DecideMissionPlan(ctx context.Context, r *pb.DecideMissionPlanRequest) (*pb.PlannedMission, error) {
	if callerSession(ctx) != "" {
		return nil, grpcError(codes.PermissionDenied, errors.New("owner approval required"))
	}
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	st, err = s.Bench.Planned.Change(st.ID, "owner", r.OperationId, r, func(st missionv2.State) (missionv2.Event, error) {
		if st.Held || st.Status != "awaiting-approval" || !st.Current(r.ExpectedGeneration) || st.Proposed == nil || st.Proposed.Digest != r.Digest {
			return missionv2.Event{}, missionv2.ErrConflict
		}
		if st.CouncilOpen() {
			return missionv2.Event{}, errors.New("council has not closed")
		}
		var verifiers map[string]string
		action := "plan.rejected"
		if r.Approve {
			for _, row := range st.ApprovalExceptions() {
				if strings.TrimSpace(r.Exceptions[row]) == "" {
					return missionv2.Event{}, fmt.Errorf("record the owner's decision for %s", row)
				}
			}
			verifiers, err = s.Bench.PinVerifiers(ctx, st)
			if err != nil {
				return missionv2.Event{}, err
			}
			action = "plan.approved"
		}
		return missionv2.Event{Type: action, Verifiers: verifiers, Note: r.Note, Exceptions: r.Exceptions}, nil
	})
	if err != nil {
		return nil, pilotError(err)
	}
	s.Bench.SchedulePlanned(st.ID)
	return wirePlannedMission(st), nil
}
func wireBoardRows(st missionv2.State, after uint64) *pb.MissionBoardEntries {
	out := &pb.MissionBoardEntries{}
	for _, p := range st.Board {
		if p.Sequence <= after {
			continue
		}
		out.Entries = append(out.Entries, &pb.MissionBoardEntry{Sequence: p.Sequence, ReplyTo: p.ReplyTo, Actor: p.Actor, Recipient: p.Recipient, Text: p.Text})
		row := out.Entries[len(out.Entries)-1]
		for _, r := range st.BoardReceipts {
			if r.Sequence == p.Sequence {
				row.Deliveries = append(row.Deliveries, &pb.PlannedBoardReceipt{Execution: r.Execution, State: r.State})
			}
		}
		if len(out.Entries) == 100 {
			break
		}
	}
	return out
}
func (s *Service) MissionBoardRead(ctx context.Context, r *pb.MissionBoardReadRequest) (*pb.MissionBoardEntries, error) {
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	if _, err = pilotActor(ctx, st, "head", "worker"); err != nil {
		return nil, err
	}
	return wireBoardRows(st, r.AfterSequence), nil
}
func (s *Service) MissionBoardPost(ctx context.Context, r *pb.MissionBoardPostRequest) (*pb.MissionBoardEntries, error) {
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	actor, err := pilotActor(ctx, st, "head", "worker")
	if err != nil {
		return nil, err
	}
	st, err = s.Bench.Planned.Change(st.ID, actor, r.OperationId, r, func(st missionv2.State) (missionv2.Event, error) {
		if st.Status == "accepted" || st.Status == "cancelled" || actor != "owner" && st.ActiveRole(actor) != "worker" && st.ActiveRole(actor) != "head" {
			return missionv2.Event{}, missionv2.ErrConflict
		}
		if r.ApprovedPlanDigest != "" && (st.Approved == nil || st.Approved.Digest != r.ApprovedPlanDigest) {
			return missionv2.Event{}, missionv2.ErrConflict
		}
		if strings.TrimSpace(r.Text) == "" || len(r.Text) > 32<<10 {
			return missionv2.Event{}, errors.New("board post needs text of at most 32 KiB")
		}
		if r.ReplyTo != 0 && !slices.ContainsFunc(st.Board, func(p missionv2.Post) bool { return p.Sequence == r.ReplyTo }) {
			return missionv2.Event{}, errors.New("unknown reply target")
		}
		target := r.Recipient
		if target == "" {
			target = "all"
		}
		if target != "all" && target != "coordinator" {
			if st.Approved == nil {
				return missionv2.Event{}, errors.New("unknown recipient")
			}
			p, err := st.ActivePlan()
			if err != nil || !slices.ContainsFunc(p.Tasks, func(t missionv2.Task) bool { return t.ID == target }) {
				return missionv2.Event{}, errors.New("unknown task recipient")
			}
		}
		return missionv2.Event{Type: "board.posted", Post: &missionv2.Post{Sequence: st.Generation + 1, Actor: actor, Recipient: target, PlanDigest: r.ApprovedPlanDigest, ReplyTo: r.ReplyTo, Text: r.Text}}, nil
	})
	if err != nil {
		return nil, pilotError(err)
	}
	s.Bench.SchedulePlanned(st.ID)
	return wireBoardRows(st, st.Generation-1), nil
}

// ReadMissionSource accepts only a member key. Repository and commit always
// come from the approved source selection, never from the agent.
func (s *Service) ReadMissionSource(ctx context.Context, r *pb.ReadMissionSourceRequest) (*pb.MissionSourceContent, error) {
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	if actor := callerSession(ctx); actor != "" && actor != "owner" {
		role := st.ActiveRole(actor)
		if role != "head" && role != "worker" {
			return nil, grpcError(codes.PermissionDenied, errors.New("audit assignment ended"))
		}
	}
	for _, src := range st.AuditSources {
		if src.Key != r.Member {
			continue
		}
		data, err := s.Bench.Collections.ReadAuditObject(ctx, src.Repository, src.Commit, r.Path, r.Tree)
		if err != nil {
			return nil, pilotError(err)
		}
		return &pb.MissionSourceContent{Commit: src.Commit, Content: data}, nil
	}
	return nil, grpcError(codes.PermissionDenied, errors.New("member outside audit scope"))
}
