package transport

import (
	"context"
	"errors"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
)

// errLegacyRetired answers a lookup that names a legacy mission: they are
// gone (MISSIONS.md), and so are the RPCs that served them.
var errLegacyRetired = errors.New("legacy missions and orchestration are retired; use planned missions (lazybox mission pilot, MISSIONS.md)")

func legacyRetired() error { return grpcError(codes.FailedPrecondition, errLegacyRetired) }

// agentError says why a conversation start was refused, in words an agent acts on.
func agentError(err error) error {
	if err == nil {
		return nil
	}
	return workError(err)
}

// sessionLineage is where a conversation sits under another, for the app.
func (s *Service) sessionLineage(ctx context.Context, e *runner.Execution) *pb.SessionLineage {
	l, ok := s.Bench.LineageOf(ctx, e)
	if !ok {
		return nil
	}
	return &pb.SessionLineage{ParentConversationId: l.Parent, ParentTitle: l.ParentTitle, Role: l.Role}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
