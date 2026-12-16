package artifacts

import "fmt"

// PeerHandoff gives both participants the same request-specific pair of
// note titles. Only Runner IDs enter the commands, never user-supplied titles.
// The other workspace is a read target only, even for a copied brief.
func PeerHandoff(request, otherWorkspace string, starter bool) string {
	if !segment.MatchString(request) || !segment.MatchString(otherWorkspace) {
		return ""
	}
	own, other := "peer", "starter"
	if starter {
		own, other = other, own
	}
	return fmt.Sprintf("\n\nIf the work needs coordination, exchange versioned notes. "+
		"Publish questions, blockers and verified results in your own workspace using `lazybox artifact put - --title \"From %s %s\" --kind notes --format markdown` (stdin). "+
		"Keep earlier context and update your note with --id ID. "+
		"Check `lazybox artifact list --collection %s` for “From %s %s”, then read it with `lazybox artifact get ID`. "+
		"Check before dependent work and at handoff. Notes do not wake either agent or grant approval. If blocked, report the outstanding question to the person.",
		own, request, otherWorkspace, other, request)
}
