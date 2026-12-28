package sessionstate

import (
	"strings"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// Work keeps the turn, provider children, managed commands and queued inputs
// separate. A checklist can remain open while all four are idle.
func Work(s *pb.Session, running, queued uint32) *pb.SessionWork {
	w := &pb.SessionWork{RunningCommands: running, QueuedCommands: queued}
	var root *pb.AgentActivity
	for _, a := range s.Agents {
		if a.Id == "root" {
			root = a
			continue
		}
		if s.Closed || a.Status != "running" && a.Status != "starting" && a.Status != "waiting_input" && a.Status != "waiting_approval" {
			continue
		}
		switch a.Kind {
		case "local_bash", "shell", "bash", "command":
			w.BackgroundShells++
		default:
			w.RunningChildren++
		}
	}
	ended := root != nil && root.TurnEndedAtUnixMillis > 0 && root.TurnEndedAtUnixMillis >= root.TurnStartedAtUnixMillis && root.LastTurnStatus != ""
	fresh := root == nil || root.TurnStartedAtUnixMillis == 0 && root.TurnEndedAtUnixMillis == 0 && root.LastTurnStatus == "" && root.Status != "running"
	f := s.FollowThrough
	w.Supervising = !s.Closed && f != nil && f.Enabled && !f.WorkspacePaused && s.GetChecklistProgress().GetManual() == 0 &&
		(f.State == "working" || f.State == "waiting" && (strings.HasPrefix(f.Reason, "Checks running") || f.Reason == "Waiting for commands" || f.Reason == "Waiting for subagents" || f.Reason == "Auto Pilot owns the CI repair"))
	switch {
	case NeedsInput(s):
		w.State = "needs-input"
	case Failure(s) != "":
		w.State = "failed"
	case s.RecoveryRequired || s.Fault == "native_exit_unconfirmed":
		w.State = "unknown"
	case !s.Closed && (s.Busy || w.RunningChildren > 0 || s.Status == "switching_profile" || !ended && (s.Status == "running" || s.Status == "starting" && !fresh || root != nil && root.Status == "running")):
		w.State = "working"
	case running > 0 || w.BackgroundShells > 0:
		w.State = "waiting"
	case queued > 0 || !s.Closed && s.Queued > 0:
		w.State = "queued"
	case w.Supervising:
		w.State = "waiting"
	case !s.Closed && (s.Status == "unknown" || s.ActivityTruncated):
		w.State = "unknown"
	default:
		w.State = "idle"
	}
	return w
}

// Current supports older Runners that did not report command counts.
func Current(s *pb.Session) *pb.SessionWork {
	if s.Work != nil && s.Work.State != "" {
		return s.Work
	}
	return Work(s, 0, 0)
}
