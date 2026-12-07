package transport

import (
	"context"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func (s *Service) ReadPullDiscussion(ctx context.Context, r *pb.PullDiscussionRequest) (*pb.PullDiscussionPage, error) {
	ref := refOf(r.Ref)
	page, err := s.Bench.ReadDiscussion(ctx, r.CollectionId, ref, r.Section, int(r.Page))
	if err != nil {
		return nil, rpcError(err)
	}
	out := &pb.PullDiscussionPage{NextPage: int32(page.Next), Labels: page.Labels, Description: page.Description}
	for _, v := range page.Entries {
		out.Entries = append(out.Entries, &pb.PullDiscussionEntry{Key: v.Key, Version: v.Version, Author: v.Author, Body: v.Body, Url: v.URL, Path: v.Path, Root: v.Root, State: v.State, Timestamp: v.Timestamp, Read: s.Bench.WorkItems().CommentRead(ref, v.Key, v.Version)})
	}
	return out, nil
}
func (s *Service) MarkPullComment(ctx context.Context, r *pb.MarkPullCommentRequest) (*pb.PullCommentMark, error) {
	if err := s.Bench.MarkDiscussion(r.CollectionId, refOf(r.Ref), r.Key, r.Version, r.Read); err != nil {
		return nil, rpcError(err)
	}
	return &pb.PullCommentMark{Read: r.Read}, nil
}
func (s *Service) ReplyToPull(ctx context.Context, r *pb.ReplyToPullRequest) (*pb.PullReply, error) {
	url, err := s.Bench.ReplyToDiscussion(ctx, r.CollectionId, refOf(r.Ref), r.Root, r.Body, r.OperationId)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.PullReply{Url: url}, nil
}
