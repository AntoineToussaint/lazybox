package transport

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/legacymissions"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sources/github"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/work"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

// Legacy missions are retired (MISSIONS.md, "Legacy missions (retired)").
// ListMissions and GetMission read them as they were; every other legacy
// mission RPC is refused (agents.go). All are the owner's, except the
// read:missions extension grant (extension_auth.go).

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

func (s *Service) ListMissions(context.Context, *pb.ListMissionsRequest) (*pb.ListMissionsResponse, error) {
	out := &pb.ListMissionsResponse{}
	if s.Bench.Legacy == nil {
		return out, nil
	}
	for _, m := range s.Bench.Legacy.Missions() {
		if !m.Deleted {
			out.Missions = append(out.Missions, wireLegacyMission(m))
		}
	}
	return out, nil
}

func (s *Service) GetMission(_ context.Context, r *pb.GetMissionRequest) (*pb.Mission, error) {
	if r.EventId != "" {
		return nil, legacyRetired()
	}
	if s.Bench.Legacy == nil {
		return nil, grpcError(codes.NotFound, os.ErrNotExist)
	}
	m, err := s.Bench.Legacy.Mission(r.MissionId)
	if err != nil {
		return nil, workError(err)
	}
	return wireLegacyMission(m), nil
}

// CreateMission and UpdateMission are retired: planned missions replace
// them. Legacy missions stay readable through ListMissions and GetMission.
func (s *Service) CreateMission(context.Context, *pb.CreateMissionRequest) (*pb.Mission, error) {
	return nil, legacyRetired()
}

func (s *Service) UpdateMission(context.Context, *pb.UpdateMissionRequest) (*pb.Mission, error) {
	return nil, legacyRetired()
}

// wireLegacyMission is a legacy mission as it was: titles, tasks and their
// last status. No live observation, cost or evidence is attached.
func wireLegacyMission(m *legacymissions.Mission) *pb.Mission {
	out := &pb.Mission{Id: m.ID, Title: m.Title, Brief: m.Brief, Process: m.Process, CollectionId: m.Workspace,
		CreatedAtUnixMillis: millis(m.Created), UpdatedAtUnixMillis: millis(m.Updated),
		Canceled: m.Canceled || m.Stopped, Accepted: m.Accepted, Deleted: m.Deleted, Ignored: uint32(m.Ignored)}
	if m.Err != nil {
		out.Error = m.Err.Error()
	}
	for _, t := range m.Tasks {
		out.Tasks = append(out.Tasks, &pb.MissionTask{Id: t.ID, Title: t.Title, Brief: t.Brief, Status: t.Status, Report: t.Report, BlockedBy: t.BlockedBy,
			CreatedAtUnixMillis: millis(t.Created), UpdatedAtUnixMillis: millis(t.Updated)})
		if t.Status == legacymissions.NeedsYou {
			out.AwaitingReview++
		}
	}
	return out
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
