package transport

import (
	"context"
	"strings"
	"time"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Admission bounds the unary calls the Runner works on at once. Every window
// polls a dozen calls every few seconds; on a starved machine they pile up,
// each holding a goroutine, database reads and locks, and every caller waits
// longer. A call that finds the Runner full waits a moment for a slot, then
// is told the Runner is busy (Unavailable, which clients retry) rather than
// queueing without end. Liveness (Version, the health check) is never held:
// it is how a client tells a busy Runner from a gone one.
type Admission struct {
	slots chan struct{}
	wait  time.Duration
}

// admissionSlots is how many unary calls run at once; admissionWait is how
// long a call waits for one.
const (
	admissionSlots = 64
	admissionWait  = 5 * time.Second
)

func NewAdmission(slots int, wait time.Duration) *Admission {
	return &Admission{slots: make(chan struct{}, slots), wait: wait}
}

// exempt is a call that is never held: the liveness checks, and the long
// polls (Wait…, FollowPipe), which wait idle for minutes for something to
// happen: counted, a few agents waiting on their commands would fill the
// Runner and lock the person out.
func exempt(method string) bool {
	if method == pb.RunnerService_Version_FullMethodName || strings.HasPrefix(method, "/grpc.health.v1.Health/") {
		return true
	}
	name := method[strings.LastIndex(method, "/")+1:]
	return strings.HasPrefix(name, "Wait") || name == "FollowPipe"
}

// admit waits for a slot, and returns its release, or Unavailable.
func (a *Admission) admit(ctx context.Context, method string) (func(), error) {
	if exempt(method) {
		return func() {}, nil
	}
	select {
	case a.slots <- struct{}{}:
		return func() { <-a.slots }, nil
	default:
	}
	timer := time.NewTimer(a.wait)
	defer timer.Stop()
	select {
	case a.slots <- struct{}{}:
		return func() { <-a.slots }, nil
	case <-timer.C:
		return nil, status.Error(codes.Unavailable, "the Runner is busy; try again in a moment")
	case <-ctx.Done():
		return nil, status.FromContextError(ctx.Err()).Err()
	}
}

// Unary is the interceptor that admits each unary call.
func (a *Admission) Unary(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	release, err := a.admit(ctx, info.FullMethod)
	if err != nil {
		return nil, err
	}
	defer release()
	return handler(ctx, req)
}
