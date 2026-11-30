package transport

import (
	"testing"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

func TestPreviewLinkIsTheOwnersAndNeverLocal(t *testing.T) {
	f := newAuthorityFixture(t)
	ctx := timeout(t)
	_, _, agent := f.open(t)
	request := &pb.PreviewLinkRequest{Url: "http://127.0.0.1:1/"}
	_, err := f.client.PreviewLink(bearer(ctx, ownerToken), request)
	expectCode(t, "a local address", err, codes.InvalidArgument)
	_, err = f.client.PreviewLink(bearer(ctx, agent), request)
	expectCode(t, "an agent", err, codes.PermissionDenied)
	_, err = f.client.PreviewLink(ctx, request)
	expectCode(t, "no credential", err, codes.Unauthenticated)
}
