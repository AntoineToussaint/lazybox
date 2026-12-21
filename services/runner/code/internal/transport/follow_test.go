package transport

import (
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"testing"
)

func TestFollowRequiresOwner(t *testing.T) {
	f := newAuthorityFixture(t)
	e, _, token := f.open(t)
	ctx := timeout(t)
	if _, err := f.client.SetWorkspaceSupervision(bearer(ctx, token), &pb.SetWorkspaceSupervisionRequest{CollectionId: e.CollectionID, Mode: "supervised"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("agent changed workspace policy: %v", err)
	}
	if _, err := f.client.SetFollowThrough(bearer(ctx, token), &pb.SetFollowThroughRequest{SessionId: e.ID, Enabled: true}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("agent changed supervision: %v", err)
	}
	if _, err := f.client.SetFollowThrough(bearer(ctx, ownerToken), &pb.SetFollowThroughRequest{SessionId: e.ID}); err != nil {
		t.Fatal(err)
	}
}
