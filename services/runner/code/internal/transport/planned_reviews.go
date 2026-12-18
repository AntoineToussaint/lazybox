package transport

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

func (s *Service) MissionReviewView(ctx context.Context, r *pb.MissionReviewViewRequest) (*pb.MissionReviewSubject, error) {
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	current := st.Seat(callerSession(ctx))
	if current == nil || current.Closed || !time.Now().Before(current.Deadline) {
		return nil, grpcError(codes.PermissionDenied, errors.New("no current review assignment"))
	}
	out := wireSubject(st, *current)
	// A consultant sees only its own role's earlier findings and the
	// responses to them: roster seats review blind to each other.
	for _, prior := range st.Rounds {
		if prior.Phase != current.Phase || prior.Number >= current.Number || prior.Cycle != current.Cycle || prior.Role != current.Role {
			continue
		}
		if prior.Review != nil {
			for _, f := range prior.Review.Findings {
				out.OwnFindings = append(out.OwnFindings, &pb.MissionReviewFinding{Id: f.ID, Claim: f.Claim, Severity: f.Severity, Class: f.Class, Citations: f.Citations, Proposal: f.Proposal, Role: prior.Role})
			}
		}
		for finding, resp := range prior.Responses {
			out.OwnResponses = append(out.OwnResponses, &pb.MissionFindingResponse{Cycle: prior.Cycle, Round: prior.Number, FindingId: finding, Decision: resp.Decision, Note: resp.Note, Task: resp.Task, Role: prior.Role})
		}
	}
	return out, nil
}

func (s *Service) MissionReviewSubmit(ctx context.Context, r *pb.MissionReviewSubmission) (*pb.MissionReviewReceipt, error) {
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	actor := callerSession(ctx)
	cr := st.CurrentRound()
	if actor == "" || cr == nil || !slices.ContainsFunc(st.Rounds, func(v missionv2.Round) bool { return v.Execution == actor }) {
		return nil, grpcError(codes.PermissionDenied, errors.New("assigned consultant required"))
	}
	rev := missionv2.Review{Verdict: r.Verdict, Criteria: r.Criteria}
	for _, f := range r.Findings {
		if f == nil {
			return nil, pilotError(errors.New("missing finding"))
		}
		rev.Findings = append(rev.Findings, missionv2.Finding{ID: f.Id, Severity: f.Severity, Class: f.Class, Claim: f.Claim, Proposal: f.Proposal, Citations: f.Citations})
	}
	// An invalid submission is recorded as a concern, never as a verdict. A
	// corrected submission uses a fresh key and supersedes the concern.
	st, err = s.Bench.Planned.Change(st.ID, actor, r.OperationId, r, func(st missionv2.State) (missionv2.Event, error) {
		if st.CurrentRound() == nil {
			return missionv2.Event{}, missionv2.ErrConflict
		}
		var assigned *missionv2.Round
		for i := range st.Rounds {
			if st.Rounds[i].Execution == actor {
				assigned = &st.Rounds[i]
				break
			}
		}
		if assigned == nil || assigned.Digest != r.Digest || assigned.Number != r.Round || assigned.Cycle != r.Cycle {
			return missionv2.Event{}, fmt.Errorf("%w: current review subject is %s", missionv2.ErrConflict, st.CurrentRound().Digest)
		}
		// Each seat reports for itself; the round stays open for the others.
		cr := st.Seat(actor)
		if cr == nil || cr.Closed || !time.Now().Before(cr.Deadline) {
			return missionv2.Event{Type: "council.late", Review: &rev, Finding: actor}, nil
		}
		if cr.Phase == "delivery" {
			p, err := missionv2.ParsePlan(st.Approved.Content)
			if err != nil {
				return missionv2.Event{}, err
			}
			for id := range rev.Criteria {
				if !slices.ContainsFunc(p.DoneWhen, func(c missionv2.Criterion) bool { return c.ID == id }) {
					return missionv2.Event{}, fmt.Errorf("unknown mission criterion %s", id)
				}
			}
		}
		if err := cr.ValidateReview(rev, func(c string) error {
			if strings.HasPrefix(c, "report@") {
				digest, line, ok := strings.Cut(strings.TrimPrefix(c, "report@"), ":")
				n, err := strconv.Atoi(line)
				if !ok || err != nil || n < 1 {
					return errors.New("expected report@digest:line")
				}
				for _, doc := range cr.Reports {
					if doc.Digest == digest && n <= strings.Count(strings.TrimSuffix(doc.Content, "\n"), "\n")+1 {
						return nil
					}
				}
				return errors.New("line absent from pinned reports")
			}
			if strings.HasPrefix(c, "plan@") {
				return missionv2.ResolvePlanCitation(cr.Plan, c)
			}
			member, rest, ok := strings.Cut(c, "@")
			if !ok {
				return errors.New("expected member@commit:path:line")
			}
			sha, rest, ok := strings.Cut(rest, ":")
			at := strings.LastIndex(rest, ":")
			if !ok || at < 1 {
				return errors.New("expected a path and line number")
			}
			line, err := strconv.Atoi(rest[at+1:])
			if err != nil {
				return err
			}
			if len(st.AuditSources) > 0 {
				// The consultant has no source worktrees. Resolve against
				// the exact Git objects exposed by the assigned review tool.
				for _, src := range st.AuditSources {
					if src.Key != member || src.Commit != sha {
						continue
					}
					body, err := s.Bench.Collections.ReadAuditObject(ctx, src.Repository, src.Commit, rest[:at], false)
					if err != nil {
						return err
					}
					if line < 1 || body == "" || line > 1+strings.Count(strings.TrimSuffix(body, "\n"), "\n") {
						return errors.New("line absent from pinned audit source")
					}
					return nil
				}
				return errors.New("citation must identify a pinned audit source")
			}
			return s.Bench.Collections.CitedLine(ctx, cr.Workspace, member, sha, rest[:at], line)
		}); err != nil {
			return missionv2.Event{Type: "council.concern", Review: &rev, Note: err.Error()}, nil
		}
		return missionv2.Event{Type: "council.reviewed", Review: &rev}, nil
	})
	if err != nil {
		return nil, pilotError(err)
	}
	cr = st.Seat(actor)
	if st.LastLate == st.Generation || cr == nil {
		return &pb.MissionReviewReceipt{Outcome: "late"}, nil
	}
	if cr.Concern != "" {
		return nil, pilotError(errors.New(cr.Concern))
	}
	if cr.Closed && cr.Outcome == "submitted" {
		s.Bench.SchedulePlanned(st.ID)
	}
	if !cr.Closed || cr.Outcome != "submitted" {
		return &pb.MissionReviewReceipt{Outcome: "late"}, nil
	}
	return &pb.MissionReviewReceipt{Outcome: "submitted"}, nil
}

func (s *Service) RespondMissionFinding(ctx context.Context, r *pb.MissionFindingResponse) (*pb.PlannedMission, error) {
	st, err := s.pilot(r.MissionId)
	if err != nil {
		return nil, pilotError(err)
	}
	actor, err := pilotActor(ctx, st, "head")
	if err != nil {
		return nil, err
	}
	st, err = s.Bench.Planned.Change(st.ID, actor, r.OperationId, r, func(st missionv2.State) (missionv2.Event, error) {
		var cr *missionv2.Round
		for _, seat := range st.Council() {
			if seat.Role == r.Role {
				cr = &seat
			}
		}
		if cr == nil || cr.Cycle != r.Cycle || cr.Number != r.Round || cr.Review == nil || !slices.ContainsFunc(cr.Review.Findings, func(f missionv2.Finding) bool { return f.ID == r.FindingId }) {
			return missionv2.Event{}, missionv2.ErrConflict
		}
		if !slices.Contains([]string{"accepted", "rejected", "deferred"}, r.Decision) || strings.TrimSpace(r.Note) == "" {
			return missionv2.Event{}, errors.New("give a finding decision and rationale")
		}
		if r.Decision == "deferred" {
			if st.Proposed == nil {
				return missionv2.Event{}, missionv2.ErrConflict
			}
			p, err := missionv2.ParsePlan(st.Proposed.Content)
			if err != nil || !slices.ContainsFunc(p.Tasks, func(t missionv2.Task) bool { return t.ID == r.Task }) {
				return missionv2.Event{}, fmt.Errorf("unknown deferred task %q", r.Task)
			}
		}
		return missionv2.Event{Type: "council.responded", Finding: r.FindingId, Role: r.Role, Response: &missionv2.Response{Decision: r.Decision, Note: r.Note, Task: r.Task}}, nil
	})
	if err != nil {
		return nil, pilotError(err)
	}
	return wirePlannedMission(st), nil
}
