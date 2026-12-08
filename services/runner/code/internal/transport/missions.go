package transport

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

// workError says why a change was refused, without the internal prefix.
func workError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, work.ErrRefused):
		return grpcError(codes.FailedPrecondition, errors.New(strings.TrimPrefix(err.Error(), work.ErrRefused.Error()+": ")))
	case errors.Is(err, os.ErrNotExist):
		return grpcError(codes.NotFound, err)
	}
	return rpcError(err)
}

// observePullRequest records what the PR loop read about a member's branch:
// the workspace delivers that pull request (a tracked item whose transitions
// fire hooks). Checks reach only attempts explicitly linked to this PR.
func (s *Service) observePullRequest(collection, member string, out *pb.PullRequestStatus) {
	if out == nil || !out.Found {
		return
	}
	s.observeLoop(collection, member, out, statusOf(out), false, time.Time{})
}

// observeLoop records a PR loop read; readAt is when it began
// (Bench.ItemReadStart), so a read overtaken by a newer one is dropped.
func (s *Service) observeLoop(collection, member string, out *pb.PullRequestStatus, status github.PullRequestStatus, created bool, readAt time.Time) {
	if out == nil || !out.Found {
		return
	}
	s.Bench.ObservePullRequestLoop(collection, member, out.GithubRepository, status, created, readAt)
}

func (s *Service) ListPromptHistory(ctx context.Context, r *pb.ListPromptHistoryRequest) (*pb.PromptHistory, error) {
	if s.Bench.Prompts == nil {
		return &pb.PromptHistory{}, nil
	}
	conversation := r.ConversationId
	if conversation != "" {
		// Any session of the conversation names it.
		if e, err := s.Bench.Get(conversation); err == nil && e.Saved.ConversationID != "" {
			conversation = e.Saved.ConversationID
		}
	}
	out := &pb.PromptHistory{}
	for _, p := range s.Bench.Prompts.History(work.HistoryQuery{Conversation: conversation, Workspace: r.CollectionId, Search: r.Search, Limit: int(r.Limit)}) {
		out.Prompts = append(out.Prompts, &pb.PromptRecord{Text: p.Text, ConversationId: p.Conversation, CollectionId: p.Workspace, SessionId: p.Execution, AtUnixMillis: p.At.UnixMilli(), Source: wireSource(p.Source)})
	}
	memory := s.Bench.Prompts.Snippets(conversation, r.CollectionId)
	out.LastSnippet, out.NextSnippets, out.RecentSnippets = memory.Last, memory.Next, memory.Recent
	return out, nil
}

func wireSource(source work.PromptSource) *pb.PromptSource {
	return &pb.PromptSource{Kind: source.Kind, SnippetKey: source.Snippet, CommandId: source.Command, MissionId: source.Mission, TaskId: source.Task}
}

func promptSource(source *pb.PromptSource) work.PromptSource {
	if source == nil {
		return work.PromptSource{}
	}
	kind := source.Kind
	switch kind {
	case "", work.SourceTyped, work.SourceSnippet, work.SourceConsole, work.SourceInbox, work.SourceMission, work.SourceHandoff:
	default:
		kind = work.SourceTyped
	}
	return work.PromptSource{Kind: kind, Snippet: source.SnippetKey, Command: source.CommandId, Mission: source.MissionId, Task: source.TaskId}
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}
