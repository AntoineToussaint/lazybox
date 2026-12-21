package transport

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// One resumable owner draft per launch context. The revision is also the
// creation key. A crash after journal commit needs no second commit to mark
// the draft confirmed.
func (s *Service) loadFactoryDraft(slot string) (*pb.FactoryDraft, string, error) {
	if slot == "" || len(slot) > 256 || s.Bench.Planned == nil {
		return nil, "", status.Error(codes.InvalidArgument, "invalid project draft context")
	}
	path := filepath.Join(s.Bench.Config.State, "missions-v2", "draft-"+missionv2.Digest(slot)+".pb")
	data, err := os.ReadFile(path)
	d := new(pb.FactoryDraft)
	if errors.Is(err, os.ErrNotExist) {
		return d, path, nil
	}
	if err != nil {
		return nil, "", rpcError(err)
	}
	if proto.Unmarshal(data, d) != nil || d.Revision == "" || d.Request != nil && d.Request.RequestKey != d.Revision {
		return nil, "", status.Error(codes.DataLoss, "unreadable project draft")
	}
	_, err = s.Bench.Planned.Get(missionv2.CreationID(d.Revision))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", rpcError(err)
	}
	d.Confirmed = err == nil
	return d, path, nil
}

// Serialize edits and confirmations of one slot. A slow repository clone
// must not block unrelated drafts, and cancelled callers must stop waiting.
func (s *Service) lockFactoryDraft(ctx context.Context, slot string) (func(), error) {
	done := make(chan struct{})
	for {
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		active, loaded := s.factoryDrafts.LoadOrStore(slot, done)
		if !loaded {
			return func() { s.factoryDrafts.Delete(slot); close(done) }, nil
		}
		select {
		case <-ctx.Done():
			return nil, status.FromContextError(ctx.Err()).Err()
		case <-active.(chan struct{}):
		}
	}
}

func (s *Service) GetFactoryDraft(ctx context.Context, r *pb.GetFactoryDraftRequest) (*pb.FactoryDraft, error) {
	unlock, err := s.lockFactoryDraft(ctx, r.Slot)
	if err != nil {
		return nil, err
	}
	defer unlock()
	d, _, err := s.loadFactoryDraft(r.Slot)
	return d, err
}

func (s *Service) SaveFactoryDraft(ctx context.Context, r *pb.SaveFactoryDraftRequest) (*pb.FactoryDraft, error) {
	unlock, err := s.lockFactoryDraft(ctx, r.Slot)
	if err != nil {
		return nil, err
	}
	defer unlock()
	d, path, err := s.loadFactoryDraft(r.Slot)
	if err != nil {
		return nil, err
	}
	// A lost save reply must be distinguishable from a competing edit.
	// Bind the client nonce to the slot, parent revision and complete request.
	revision := rand.Text()
	if r.Request.GetRequestKey() != "" {
		body, err := (proto.MarshalOptions{Deterministic: true}).Marshal(r)
		if err != nil {
			return nil, rpcError(err)
		}
		revision = missionv2.Digest(string(body))
		if d.Revision == revision {
			return d, nil
		}
	}
	if d.Revision != r.ExpectedRevision {
		return nil, status.Error(codes.Aborted, "project draft changed in another window. Reopen New project to review it")
	}
	// Confirmation changes the journal, not the revision. A window that
	// loaded the unconfirmed draft must not turn it into a second project.
	if d.Confirmed && !r.NewProject {
		return nil, status.Errorf(codes.FailedPrecondition, "this draft already started project %s. Open it in Factory or reopen New project to start a separate project", missionv2.CreationID(d.Revision))
	}
	if r.NewProject && (!d.Confirmed || r.Request == nil) {
		return nil, status.Error(codes.FailedPrecondition, "a new project requires a fresh goal and a confirmed previous draft")
	}
	if r.Request != nil && (strings.TrimSpace(r.Request.Goal) == "" || len(r.Request.Goal) > 65536 || proto.Size(r.Request) > 256<<10) {
		return nil, status.Error(codes.InvalidArgument, "enter a goal up to 64 KiB")
	}
	next := &pb.FactoryDraft{Revision: revision}
	if r.Request != nil {
		next.Request = proto.Clone(r.Request).(*pb.CreatePlannedMissionRequest)
		next.Request.RequestKey = next.Revision
	}
	raw, err := proto.Marshal(next)
	if err != nil {
		return nil, rpcError(err)
	}
	if err = atomicfile.WriteFile(path, raw); err != nil {
		return nil, rpcError(err)
	}
	return next, nil
}

func (s *Service) ConfirmFactoryDraft(ctx context.Context, r *pb.ConfirmFactoryDraftRequest) (*pb.PlannedMission, error) {
	unlock, err := s.lockFactoryDraft(ctx, r.Slot)
	if err != nil {
		return nil, err
	}
	defer unlock()
	d, _, err := s.loadFactoryDraft(r.Slot)
	if err != nil {
		return nil, err
	}
	if d.Request == nil || d.Revision != r.Revision {
		return nil, status.Error(codes.Aborted, "project draft changed. Review the latest scope before starting")
	}
	if d.Confirmed {
		st, err := s.pilot(missionv2.CreationID(d.Revision))
		if err != nil {
			return nil, err
		}
		return wirePlannedMission(st), nil
	}
	return s.CreatePlannedMission(ctx, d.Request)
}
