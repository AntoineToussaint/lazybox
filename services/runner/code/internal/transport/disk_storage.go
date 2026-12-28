package transport

import (
	"context"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/extensions/diskcleanup"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func storageItems(rows []diskcleanup.Candidate) []*pb.StorageItem {
	var result []*pb.StorageItem
	for _, item := range rows {
		row := &pb.StorageItem{Key: item.Key, Label: item.Label, Path: item.Path, Note: item.Note, Issue: item.Issue, Unknown: item.Bytes == nil}
		if item.Bytes != nil {
			row.Bytes = *item.Bytes
		}
		result = append(result, row)
	}
	return result
}

func (s *Service) ManageDiskStorage(ctx context.Context, r *pb.DiskStorageRequest) (*pb.DiskStorage, error) {
	v, err := s.Bench.Extensions().ManageStorage(ctx, power.StorageRequest{Action: r.Action, Keys: r.Keys, Directory: r.Directory, ScannedAt: r.ScannedAt, Threshold: r.ThresholdGib})
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, err.Error())
	}
	out := &pb.DiskStorage{Supported: v.Supported, Free: v.Free, Total: v.Report.Scan.Disk.Total, Items: storageItems(v.Report.Scan.Targets), Warnings: v.Report.Scan.Warnings, ThresholdGib: v.Threshold, Keys: v.Keys, LastResult: v.LastResult, Directories: storageItems(v.Directories), Directory: r.Directory}
	if !v.Report.At.IsZero() {
		out.ScannedAt = v.Report.At.UnixMilli()
	}
	if v.Warning != "" {
		out.Warnings = append(out.Warnings, v.Warning)
	}
	for _, point := range v.History {
		out.History = append(out.History, &pb.StorageSample{At: point.At, Free: point.Free, Sizes: point.Sizes})
	}
	return out, nil
}
