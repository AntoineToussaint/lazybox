package transport

import (
	"context"
	"errors"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/linkpreview"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

var linkPreviews = linkpreview.New()

// PreviewLink contacts the site of a link the person asked to preview. Only
// the owner may: agent and terminal credentials (auth.go) and paired phones
// (device_auth.go) cannot call it.
func (s *Service) PreviewLink(ctx context.Context, r *pb.PreviewLinkRequest) (*pb.LinkPreview, error) {
	preview, err := linkPreviews.Fetch(ctx, r.Url)
	switch {
	case errors.Is(err, linkpreview.ErrRefused):
		return nil, grpcError(codes.InvalidArgument, linkpreview.ErrRefused)
	case err != nil:
		return nil, grpcError(codes.Unavailable, err)
	}
	return &pb.LinkPreview{Title: preview.Title, Image: preview.Image, ImageMediaType: preview.MediaType, Icon: preview.Icon}, nil
}
