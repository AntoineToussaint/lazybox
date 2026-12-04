package transport

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

// AgentMissionBoard exposes only shared posts from a mission the caller participates in.
func (s *Service) AgentMissionBoard(ctx context.Context, r *pb.AgentMissionBoardRequest) (*pb.AgentMissionBoardResponse, error) {
	execution, err := s.Bench.Get(r.SessionId)
	if err != nil || execution.Archived {
		return nil, grpcError(codes.PermissionDenied, errors.New("active mission participant required"))
	}
	conversation := execution.Saved.ConversationID
	if conversation == "" {
		conversation = execution.ID
	}
	store, err := s.missions()
	if err != nil {
		return nil, err
	}
	var state *work.State
	for _, m := range store.Missions() {
		if m.Err != nil || (r.MissionId != "" && m.State.ID != r.MissionId) || m.State.BoardMember(conversation) == "" {
			continue
		}
		if state != nil {
			return nil, grpcError(codes.InvalidArgument, errors.New("choose a mission with --mission ID"))
		}
		state = m.State
	}
	if state == nil {
		return nil, grpcError(codes.PermissionDenied, errors.New("active mission participant required"))
	}
	if p := r.Post; p != nil {
		if r.OperationId == "" || len(r.OperationId) > 128 {
			return nil, grpcError(codes.InvalidArgument, errors.New("post requires an operation id up to 128 bytes"))
		}
		key := fmt.Sprintf("board/%x", sha256.Sum256([]byte(conversation+"\x00"+r.OperationId)))
		state, _, err = store.Append(state.ID, work.Draft{Type: work.BoardPosted, Subject: work.MissionSubject, Actor: work.Actor{Kind: work.ActorAgent, Conversation: conversation, Execution: execution.ID}, Idempotency: key, Payload: work.MessagePayload{Shared: true, ReplyTo: p.ReplyTo, Tasks: p.TaskIds, Text: p.Text}})
		if err != nil {
			return nil, workError(err)
		}
		event, ok := state.Event(key)
		if !ok {
			return nil, grpcError(codes.Internal, errors.New("post unavailable"))
		}
		for _, m := range state.Messages {
			if m.Message == event.ID {
				return &pb.AgentMissionBoardResponse{MissionId: state.ID, Messages: []*pb.MissionMessage{wireBoardMessage(state, m)}}, nil
			}
		}
		return nil, grpcError(codes.Internal, errors.New("post missing from journal projection"))
	}
	out := &pb.AgentMissionBoardResponse{MissionId: state.ID}
	for _, m := range state.Messages {
		if m.Kind != "board" || m.Seq <= r.AfterSeq {
			continue
		}
		if len(out.Messages) == 100 {
			out.HasMore = true
			break
		}
		out.Messages = append(out.Messages, wireBoardMessage(state, m))
	}
	return out, nil
}
