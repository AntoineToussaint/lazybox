package runner

import (
	"encoding/json"
	"slices"
	"sort"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
)

// A handoff's evidence travels inside one message to the next agent, whose
// size the engine limits (and a subscription switch cuts at 128 KiB). A long
// conversation has run thousands of commands, some with a script for an
// argument: listing them all made a brief no agent could be given. These
// budgets keep the evidence a summary, whatever the conversation ran.
const (
	// evidenceCommandBytes bounds the commands listed, as JSON.
	evidenceCommandBytes = 48 << 10
	// evidenceArgumentBytes bounds one argument of a listed command, and its
	// title: a `lazybox run` is titled with its whole command line.
	evidenceArgumentBytes = 512
	// evidenceStatusBytes bounds the working-tree states of all repositories together.
	evidenceStatusBytes = 48 << 10
)

// evidenceCommands is the commands a handoff names: those still running
// first (the next agent has to know about a live server), then the most
// recent, within evidenceCommandBytes. omitted counts the ones left out.
func evidenceCommands(ran []commands.Status) (listed []commands.Status, omitted int) {
	all := slices.Clone(ran)
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Done != all[j].Done {
			return !all[i].Done
		}
		if all[i].StartedAt != all[j].StartedAt {
			return all[i].StartedAt > all[j].StartedAt
		}
		return all[i].ID > all[j].ID
	})
	listed = []commands.Status{}
	size := 0
	for i, status := range all {
		status.Spec.Argv = shortArguments(status.Spec.Argv)
		status.Spec.Title = shortArgument(status.Spec.Title)
		data, err := json.Marshal(status)
		if err != nil || size+len(data)+1 > evidenceCommandBytes {
			return listed, len(all) - i
		}
		size += len(data) + 1
		listed = append(listed, status)
	}
	return listed, 0
}

// shortArguments cuts each argument that is longer than a command line reads
// (a script passed to `sh -c`), keeping its start and saying how much went.
func shortArguments(argv []string) []string {
	if argv == nil {
		return nil
	}
	out := make([]string, len(argv))
	for i, argument := range argv {
		out[i] = shortArgument(argument)
	}
	return out
}

func shortArgument(argument string) string {
	if len(argument) > evidenceArgumentBytes {
		return cutUTF8(argument, evidenceArgumentBytes) + "… [shortened]"
	}
	return argument
}

// evidenceRevisions shares evidenceStatusBytes between the repositories'
// working-tree states, marking each one it cut.
func evidenceRevisions(revisions []collections.RevisionEvidence) []collections.RevisionEvidence {
	if len(revisions) == 0 {
		return revisions
	}
	each := evidenceStatusBytes / len(revisions)
	out := make([]collections.RevisionEvidence, len(revisions))
	for i, revision := range revisions {
		if len(revision.Status) > each {
			revision.Status = cutUTF8(revision.Status, each)
			revision.StatusMayBeTruncated = true
		}
		out[i] = revision
	}
	return out
}

// cutUTF8 is the longest prefix of text within limit bytes that does not end inside a character.
func cutUTF8(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && text[limit]&0xC0 == 0x80 {
		limit--
	}
	return text[:limit]
}
