package sessionstate

import (
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"testing"
)

func TestSessionWork(t *testing.T) {
	s := &pb.Session{Status: "running", Agents: []*pb.AgentActivity{{Id: "root", Status: "done", TurnStartedAtUnixMillis: 1, TurnEndedAtUnixMillis: 2, LastTurnStatus: "completed"}}}
	check := func(r, q uint32, want string) {
		t.Helper()
		if w := Work(s, r, q); w.State != want || w.RunningCommands != r || w.QueuedCommands != q {
			t.Fatalf("want %s, got %v", want, w)
		}
	}
	check(0, 0, "idle")
	check(2, 0, "waiting")
	check(0, 2, "queued")
	s.Agents = append(s.Agents, &pb.AgentActivity{Id: "child", Kind: "local_bash", Status: "running"})
	check(0, 0, "waiting")
	s.Agents[1].Kind = "agent"
	check(2, 1, "working")
	s.Pending = []*pb.AgentEvent{{Type: "repository_request"}}
	check(2, 1, "needs-input")
	s = &pb.Session{Status: "starting"}
	check(0, 0, "idle")
	s.Queued = 1
	check(0, 0, "queued")
	s = &pb.Session{Status: "done", FollowThrough: &pb.FollowThrough{Enabled: true, State: "waiting", Reason: "Checks running · PR"}}
	check(0, 0, "waiting")
	s.FollowThrough.WorkspacePaused = true
	check(0, 0, "idle")
	s = &pb.Session{Closed: true, Fault: "native_exit_unconfirmed"}
	check(0, 0, "unknown")
}
