package transport

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// PlannedReviewTool uses the authenticated execution the provider adapter
// bound to this tool. No mission or principal supplied by the model grants access.
func (s *Service) PlannedReviewTool(ctx context.Context, execution string, raw json.RawMessage) (string, error) {
	id, role := s.Bench.PlannedPrincipal(execution)
	ctx = context.WithValue(ctx, principalKey{}, principal{session: execution})
	var req struct{ Action, Member, Path, Payload string }
	if err := json.Unmarshal(raw, &req); err != nil {
		return "", err
	}
	// A submission after the round closed still reaches the Runner, which
	// records it as late (stored, not counted) instead of losing it.
	if req.Action == "submit" && (role == "consultant" || role == "revoked" && s.Bench.WasMissionConsultant(id, execution)) {
		r := new(pb.MissionReviewSubmission)
		if err := protojson.Unmarshal([]byte(req.Payload), r); err != nil || r.MissionId != id {
			return "", errors.New("request must name the assigned mission")
		}
		receipt, err := s.MissionReviewSubmit(ctx, r)
		if err != nil {
			return "", err
		}
		body, err := protojson.Marshal(receipt)
		return string(body), err
	}
	if role != "consultant" {
		return "", errors.New("review assignment ended")
	}
	view, err := s.MissionReviewView(ctx, &pb.MissionReviewViewRequest{MissionId: id})
	if err != nil {
		return "", err
	}
	var result proto.Message
	switch req.Action {
	case "view":
		result = view
	case "file", "tree":
		st, err := s.pilot(id)
		if err != nil {
			return "", err
		}
		cr := st.Seat(execution)
		if cr == nil || cr.Closed {
			return "", errors.New("review assignment ended")
		}
		for _, m := range view.Members {
			if m.Key == req.Member {
				if len(st.AuditSources) > 0 {
					return s.Bench.Collections.ReadAuditObject(ctx, m.RepositoryId, m.Commit, req.Path, req.Action == "tree")
				}
				return s.Bench.Collections.ReadReviewObject(ctx, cr.Workspace, m.Key, m.Commit, req.Path, req.Action == "tree")
			}
		}
		return "", errors.New("select a member of the review snapshot")
	case "submit":
		r := new(pb.MissionReviewSubmission)
		if err = protojson.Unmarshal([]byte(req.Payload), r); err == nil && r.MissionId == id {
			result, err = s.MissionReviewSubmit(ctx, r)
		}
	case "check":
		r := new(pb.MissionCheckRequest)
		if err = protojson.Unmarshal([]byte(req.Payload), r); err == nil && r.MissionId == id {
			result, err = s.MissionCheck(ctx, r)
		}
	default:
		return "", agent.ErrUnsupported
	}
	if err != nil {
		return "", err
	}
	if result == nil {
		return "", errors.New("request must name the assigned mission")
	}
	body, err := protojson.Marshal(result)
	return string(body), err
}
