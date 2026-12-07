package runner

import (
	"slices"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
)

// reviewLoopMigration is the preferences migration that brings the review
// loop's default, findings going to the author on their own, to settings
// saved before it was the default.
const reviewLoopMigration = 2

// NoticeReviewLoopAutomatic: review findings now reach the author without
// the person sending them; the migration changed a saved "ask".
const NoticeReviewLoopAutomatic = "review-loop-automatic"

// migrateReviewLoop runs once per Runner state. The loop's default was "ask"
// until findings went to the author automatically, and the Settings page
// saved the default it showed as if the person had chosen it: a saved "ask"
// cannot be told from the old default, and kept everyone who had ever saved
// their agent settings sending findings by hand. It becomes the default
// (stored as none, so a later default reaches it too), and a notice says so
// and where to choose "ask" again. "off" was never a default and is kept;
// an "ask" chosen after this is kept.
func (b *Bench) migrateReviewLoop() error {
	return b.Preferences.Migrate(reviewLoopMigration, func(d *preferences.Data) {
		if d.Review.Loop != reviews.LoopAsk {
			return
		}
		d.Review.Loop = ""
		if !slices.Contains(d.Notices, NoticeReviewLoopAutomatic) {
			d.Notices = append(d.Notices, NoticeReviewLoopAutomatic)
		}
	})
}
