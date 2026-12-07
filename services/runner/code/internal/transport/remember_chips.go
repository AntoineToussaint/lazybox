package transport

import (
	"context"
	"errors"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

// "Remember?" chips (runner/remember_chips.go): they reach every window with
// the conversation's session (Session.remember_chips), as an agent's profile
// proposal does; the person decides with DecideRememberChip, owner only.

func (s *Service) wireRememberChip(c runner.RememberChip) *pb.RememberChip {
	repository, personal := s.Bench.RememberChoices(c)
	return &pb.RememberChip{Id: c.ID, OperationId: c.Operation, ConversationId: c.Conversation, SessionId: c.Session, CollectionId: c.Workspace, Text: c.Text, Section: c.Section, TargetPath: c.Target,
		Status: c.Status, LessonKey: c.Lesson, CreatedAtUnixMillis: c.CreatedAt, DecidedAtUnixMillis: c.DecidedAt, RepositoryAvailable: repository, PersonalAvailable: personal}
}

func (s *Service) rememberChips(conversation string) []*pb.RememberChip {
	var out []*pb.RememberChip
	for _, c := range s.Bench.RememberChips(conversation) {
		out = append(out, s.wireRememberChip(c))
	}
	return out
}

func (s *Service) DecideRememberChip(ctx context.Context, r *pb.DecideRememberChipRequest) (*pb.RememberChip, error) {
	chip, err := s.Bench.DecideRememberChip(ctx, r.ChipId, r.Choice)
	if errors.Is(err, runner.ErrRememberChip) {
		return nil, grpcError(codes.InvalidArgument, err)
	}
	if err != nil {
		return nil, lessonError(err)
	}
	return s.wireRememberChip(chip), nil
}
