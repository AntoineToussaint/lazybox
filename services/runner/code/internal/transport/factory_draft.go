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
	if proto.Unmarshal(data, d) != nil || d.Revision == "" {
		return nil, "", status.Error(codes.DataLoss, "unreadable project draft")
	}
	_, err = s.Bench.Planned.Get(missionv2.CreationID(d.Revision))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, "", rpcError(err)
	}
	d.Confirmed = err == nil
	return d, path, nil
}

func (s *Service) GetFactoryDraft(_ context.Context, r *pb.GetFactoryDraftRequest) (*pb.FactoryDraft, error) {
	s.factoryDraft.Lock()
	defer s.factoryDraft.Unlock()
	d, _, err := s.loadFactoryDraft(r.Slot)
	return d, err
}

func (s *Service) SaveFactoryDraft(_ context.Context, r *pb.SaveFactoryDraftRequest) (*pb.FactoryDraft, error) {
	s.factoryDraft.Lock()
	defer s.factoryDraft.Unlock()
	d, path, err := s.loadFactoryDraft(r.Slot)
	if err != nil {
		return nil, err
	}
	if d.Revision != r.ExpectedRevision {
		return nil, status.Error(codes.Aborted, "project draft changed in another window. Reopen New project to review it")
	}
	if r.Request != nil && (strings.TrimSpace(r.Request.Goal) == "" || len(r.Request.Goal) > 65536 || proto.Size(r.Request) > 256<<10) {
		return nil, status.Error(codes.InvalidArgument, "enter a goal up to 64 KiB")
	}
	next := &pb.FactoryDraft{Revision: rand.Text(), Request: r.Request}
	if next.Request != nil {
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
	s.factoryDraft.Lock()
	defer s.factoryDraft.Unlock()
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
