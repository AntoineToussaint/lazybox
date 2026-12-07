package runner

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
)

func parseArtifactScope(scope string) (string, uint32, error) {
	ref, ok := strings.CutPrefix(scope, "artifact:")
	id, number, versioned := strings.Cut(ref, "@")
	n, err := strconv.ParseUint(number, 10, 32)
	if !ok || !versioned || id == "" || strings.ContainsAny(id, "/\\ \t\r\n") || err != nil || n == 0 {
		return "", 0, fmt.Errorf("expected artifact:<id>@<version>, got %q", scope)
	}
	return id, uint32(n), nil
}

func artifactRef(id string, version uint32) string { return fmt.Sprintf("artifact:%s@%d", id, version) }

func quotedArtifact(doc artifacts.Document) string {
	return fmt.Sprintf("%s · %s\nRead the complete version with lazybox artifact get %s --version %d.\n\n> %s", doc.Title, artifactRef(doc.ID, doc.ContentVersion), doc.ID, doc.ContentVersion, strings.ReplaceAll(truncateRunes(doc.Content, 16000), "\n", "\n> "))
}

// artifactChanges trims the unchanged prefix and suffix of two versions and shows the replacement.
func artifactChanges(old, next artifacts.Document) string {
	before, after := strings.Split(old.Content, "\n"), strings.Split(next.Content, "\n")
	for len(before) > 0 && len(after) > 0 && before[0] == after[0] {
		before, after = before[1:], after[1:]
	}
	for len(before) > 0 && len(after) > 0 && before[len(before)-1] == after[len(after)-1] {
		before, after = before[:len(before)-1], after[:len(after)-1]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Changes from %s to %s\n", artifactRef(old.ID, old.ContentVersion), artifactRef(next.ID, next.ContentVersion))
	for _, line := range before {
		fmt.Fprintln(&b, "- "+line)
	}
	for _, line := range after {
		fmt.Fprintln(&b, "+ "+line)
	}
	return truncateRunes(b.String(), 16000)
}

// A published revision is the planner's repair. Consume it once, even if the Runner
// sees it both at the end of a turn and in its review reconciliation pass.
func (b *Bench) advanceArtifactReview(workspace string, run reviews.Run) error {
	if run.ArtifactID == "" || run.Phase != reviews.PhaseFixing || run.Paused || !run.Active() {
		return nil
	}
	doc, err := b.Artifacts.Get(workspace, run.ArtifactID, 0)
	if err != nil || doc.ContentVersion <= run.ArtifactVersion {
		return err
	}
	var action reviews.Action
	_, err = b.Reviews.Update(workspace, func(rv *reviews.Review) error {
		for i := range rv.Runs {
			r := &rv.Runs[i]
			if r.ID != run.ID {
				continue
			}
			if r.ArtifactVersion >= doc.ContentVersion || r.Paused || r.Phase != reviews.PhaseFixing {
				return reviews.Unchanged
			}
			// Artifact version is a monotonic repair sequence, just as turn seq is for code reviews.
			now := time.Now().Unix()
			action, err = reviews.AuthorTurnEnded(rv, r.ID, int(doc.ContentVersion), now, 1, now)
			if err != nil {
				return err
			}
			if action.Rereview {
				r.PreviousArtifactVersion, r.ArtifactVersion = r.ArtifactVersion, doc.ContentVersion
			}
			run = *r
			return nil
		}
		return reviews.Unchanged
	})
	if err == nil {
		b.reviewAct(workspace, run, action)
	}
	return err
}
