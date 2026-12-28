package transport

import (
	"context"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/substrate"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// HostedService is the single-checkout fixture surface. Register only behind
// owner authorization. Unsupported RPCs never dispatch to a control Bench.
type HostedService struct {
	pb.UnimplementedRunnerServiceServer
	workspace *substrate.Workspace
}

func NewHostedService(w *substrate.Workspace) pb.RunnerServiceServer {
	return &HostedService{workspace: w}
}

var outside = status.Error(codes.PermissionDenied, "outside hosted workspace")

func (s *HostedService) OpenTerminal(_ context.Context, r *pb.OpenTerminalRequest) (*pb.TerminalStatus, error) {
	if r.CollectionId != s.workspace.ID() || r.Directory != "" || r.UserHome || r.RepositoryHome != "" || r.Run != "" {
		return nil, outside
	}
	cols, rows, err := terminalSize(r.Cols, r.Rows)
	if err != nil {
		return nil, rpcError(err)
	}
	t, err := s.workspace.Start(r.RequestKey, cols, rows)
	if err != nil {
		return nil, rpcError(err)
	}
	return wireTerminal(t.Status()), nil
}
func (s *HostedService) ListTerminals(_ context.Context, r *pb.ListTerminalsRequest) (*pb.ListTerminalsResponse, error) {
	if r.CollectionId != s.workspace.ID() {
		return nil, outside
	}
	out := &pb.ListTerminalsResponse{}
	for _, t := range s.workspace.List() {
		out.Terminals = append(out.Terminals, wireTerminal(t))
	}
	return out, nil
}
func (s *HostedService) CloseTerminal(ctx context.Context, r *pb.TerminalRequest) (*pb.TerminalStatus, error) {
	t, err := s.workspace.Terminal(r.TerminalId)
	if err != nil {
		return nil, rpcError(err)
	}
	if err = s.workspace.CloseTerminal(ctx, r.TerminalId); err != nil {
		return nil, rpcError(err)
	}
	return wireTerminal(t.Status()), nil
}
func (s *HostedService) ListWorkspaceChanges(ctx context.Context, r *pb.WorkspaceChangesRequest) (*pb.WorkspaceChanges, error) {
	if r.CollectionId != s.workspace.ID() || r.Compare != "" {
		return nil, outside
	}
	st, err := s.workspace.Changes(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	row := &pb.RepositoryChanges{Member: r.CollectionId, Branch: st.Branch, Head: st.Head, Truncated: st.Truncated}
	for _, f := range st.Files {
		row.Files = append(row.Files, changedFile(f))
	}
	return &pb.WorkspaceChanges{Repositories: []*pb.RepositoryChanges{row}}, nil
}
func (s *HostedService) ReadWorkspaceDiff(ctx context.Context, r *pb.WorkspaceDiffRequest) (*pb.WorkspaceDiff, error) {
	if r.CollectionId != s.workspace.ID() || r.Member != r.CollectionId || r.Committed || r.Compare != "" {
		return nil, outside
	}
	d, err := s.workspace.Diff(ctx, r.Path, r.Staged)
	if err != nil {
		return nil, rpcError(err)
	}
	return &pb.WorkspaceDiff{Text: d.Text, Truncated: d.Truncated, Binary: d.Binary}, nil
}
func (s *HostedService) ReadWorkspaceFile(ctx context.Context, r *pb.WorkspaceFileRequest) (*pb.WorkspaceFile, error) {
	return readWorkspaceFile(ctx, s.workspace, r)
}
func (s *HostedService) SaveWorkspaceFile(ctx context.Context, r *pb.SaveWorkspaceFileRequest) (*pb.WorkspaceFile, error) {
	return saveWorkspaceFile(ctx, s.workspace, r)
}
func (s *HostedService) SearchWorkspaceFiles(ctx context.Context, r *pb.SearchWorkspaceFilesRequest) (*pb.WorkspaceFileSearch, error) {
	return searchWorkspaceFiles(ctx, s.workspace, r)
}
func (s *HostedService) WriteTerminal(ctx context.Context, r *pb.WriteTerminalRequest) (*pb.TerminalStatus, error) {
	return writeTerminal(s.workspace.Terminal, ctx, r)
}
func (s *HostedService) ResizeTerminal(ctx context.Context, r *pb.ResizeTerminalRequest) (*pb.TerminalStatus, error) {
	return resizeTerminal(s.workspace.Terminal, ctx, r)
}
func (s *HostedService) WatchTerminal(r *pb.WatchTerminalRequest, stream grpc.ServerStreamingServer[pb.TerminalEvent]) error {
	return watchTerminal(s.workspace.Terminal, r, stream)
}
