// Package sessionstate shares operational inbox rules between the CLI and
// phone notifications. Keep these in step with surfaces/attention.ts.
package sessionstate

import pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"

// NeedsInput includes the interval before the request payload arrives.
func NeedsInput(s *pb.Session) bool {
	return !s.Closed && (len(s.Pending) > 0 || s.Status == "waiting_input" || s.Status == "waiting_approval")
}

// Failure returns a diagnostic for the CLI. Push notifications use only
// the classification, never the fault text.
func Failure(s *pb.Session) string {
	if s.Fault != "" && s.Fault != "native_exit_unconfirmed" {
		return s.Fault
	}
	if s.Status == "failed" {
		return "the last turn failed"
	}
	if s.Historical {
		for _, a := range s.Agents {
			if a.Status == "interrupted" {
				return "the Runner could not reattach after restart"
			}
		}
	}
	return ""
}
