package transport

import (
	"context"
	"errors"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

// The Learning inbox (runner/lessons_inbox.go). Owner only: the authority
// interceptor admits no agent or device credential to these.

func wireLesson(item runner.LessonItem) *pb.LessonProposal {
	p := item.Proposal
	out := &pb.LessonProposal{Key: item.Key, CollectionId: item.Workspace, CollectionName: item.WorkspaceName, CollectionDeleted: item.WorkspaceDeleted, ArtifactId: item.Artifact, ReviewTitle: item.ReviewTitle, ReviewedAtUnixMillis: item.ReviewedAt,
		Title: p.Title, Scope: p.Scope, Section: p.Section, Find: p.Edit.Find, Text: p.Edit.Text, Rationale: p.Rationale, Status: item.Status, Edited: item.Edited, PreviouslyRejected: item.PreviouslyRejected,
		AppliedTo: item.Decision.AppliedTo, PullRequestUrl: item.Decision.PullRequest, PullRequestNumber: item.Decision.Number, Repository: item.Decision.Repository, AppliedCollectionId: item.Decision.Workspace, Branch: item.Decision.Branch}
	if p.Target != nil {
		out.Path, out.NewFile = p.Target.Path, p.Target.New
	}
	for _, e := range p.Evidence {
		out.Evidence = append(out.Evidence, &pb.LessonEvidence{Quote: e.Quote, ConversationId: e.Conversation, Turn: e.Turn})
	}
	return out
}

func lessonError(err error) error {
	switch {
	case errors.Is(err, runner.ErrInvalidLesson):
		return grpcError(codes.InvalidArgument, err)
	case errors.Is(err, runner.ErrGitHubNotConnected):
		return grpcError(codes.FailedPrecondition, err)
	}
	return rpcError(err)
}

func (s *Service) ListLessons(ctx context.Context, _ *pb.ListLessonsRequest) (*pb.LessonInbox, error) {
	inbox, err := s.Bench.ListLessons(ctx)
	if err != nil {
		return nil, lessonError(err)
	}
	out := &pb.LessonInbox{Pending: uint32(inbox.Pending), GithubConnected: inbox.GitHubConnected}
	for _, item := range inbox.Items {
		out.Proposals = append(out.Proposals, wireLesson(item))
	}
	for _, r := range inbox.Reviews {
		out.Reviews = append(out.Reviews, &pb.LessonReviewResult{CollectionId: r.Workspace, CollectionName: r.WorkspaceName, CollectionDeleted: r.WorkspaceDeleted, ArtifactId: r.Artifact, Title: r.Title, Outcome: r.Outcome, Summary: r.Summary, AtUnixMillis: r.At})
	}
	return out, nil
}

func (s *Service) DecideLesson(ctx context.Context, r *pb.DecideLessonRequest) (*pb.LessonProposal, error) {
	item, err := s.Bench.DecideLesson(ctx, r.Key, r.Decision, r.Find, r.Text)
	if err != nil {
		return nil, lessonError(err)
	}
	return wireLesson(item), nil
}

func (s *Service) ApplyLessons(ctx context.Context, r *pb.ApplyLessonsRequest) (*pb.LessonApplication, error) {
	applied, err := s.Bench.ApplyLessons(ctx, r.Keys)
	if err != nil {
		return nil, lessonError(err)
	}
	out := &pb.LessonApplication{CollectionId: applied.Workspace, Member: applied.Member, Branch: applied.Branch, Repository: applied.Repository, PullRequestUrl: applied.PullRequest, PullRequestNumber: applied.Number, Commit: applied.Commit}
	for _, item := range applied.Items {
		out.Proposals = append(out.Proposals, wireLesson(item))
	}
	return out, nil
}

func (s *Service) AddLessonToKnowMe(ctx context.Context, r *pb.AddLessonToKnowMeRequest) (*pb.LessonProposal, error) {
	item, err := s.Bench.AddLessonToKnowMe(ctx, r.Key)
	if err != nil {
		return nil, lessonError(err)
	}
	return wireLesson(item), nil
}
