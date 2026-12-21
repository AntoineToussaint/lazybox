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
	return fmt.Sprintf("\n\nLazybox sends a short excerpt of the peer's first successful reply back to the starter once, including after a retry. Include the report ID and version in that reply when applicable. If the work needs coordination, exchange versioned notes. "+
		"Publish questions, blockers and verified results in your own workspace using `lazybox artifact put - --title \"From %s %s\" --kind notes --format markdown` (stdin). "+
		"Update your note with --id ID. Include Depends on (required result and owner) and Outcome (waiting, blocked or verified, with evidence and next action). "+
		"Read the other note with `lazybox artifact get --collection %s --title \"From %s %s\"`. Cite its ID@version when relying on it. "+
		"If unavailable, check `lazybox artifact list --collection %s` and read by ID. "+
		"Check before dependent work and re-read the note before claiming completion. If its ID or version changed, reconcile the change and recheck affected work. "+
		"If required evidence is unavailable, mark the dependency unverified and continue independent work. Notes do not wake either agent or grant approval. If blocked, report the outstanding question to the person.",
		own, request, otherWorkspace, other, request, otherWorkspace)
}
