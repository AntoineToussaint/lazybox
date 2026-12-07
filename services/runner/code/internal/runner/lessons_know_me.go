package runner

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
)

// PersonalLesson is a lesson about the person, not a repository: a lasting
// preference a review found in their own words, with its evidence. The
// Learning inbox's "Add to Know Me" files it (AddLessonToKnowMe).
type PersonalLesson struct {
	// Section is where it joins the profile: style, verification or ask
	// (artifacts.PersonalSections).
	Section string
	// Text is the lesson, as the person accepted it.
	Text  string
	Title string
	// Evidence is the quotes and conversations it came from.
	Evidence []artifacts.LessonEvidence
	// Source is its inbox key, "<workspace>/<report>/<proposal id>".
	Source string
}

// AddPersonalLesson is THE seam between Lessons and the person's profile:
// the one place a personal lesson is filed. It is called by the inbox's
// "Add to Know Me" (RPC AddLessonToKnowMe) and by nothing else.
//
// Today it appends the lesson, as one line, to Clone Me's confirmed profile
// (clone-preferences.json, the profile CloneProfile and SaveCloneProfile
// edit): style to Style, verification to Testing, ask to AskWhen, under the
// same lock, limit and revision as an interview save, so an open interview
// sees the profile changed. A line already there is not added twice.
//
// Know Me re-points this function at its own store (its merged About-you
// profile, with each item's origin): keep the signature, file l there, and
// keep l.Evidence and l.Source as the item's origin.
func (b *Bench) AddPersonalLesson(_ context.Context, l PersonalLesson) error {
	if !b.workflowEnabled(power.GrantClone) {
		return errors.New("turn on Clone Me first: Settings → Extensions")
	}
	line := strings.Join(strings.Fields(l.Text), " ")
	if line == "" || !slices.Contains(artifacts.PersonalSections, l.Section) {
		return errors.New("a personal lesson needs text and a section: style, verification or ask")
	}
	b.cloneMu.Lock()
	defer b.cloneMu.Unlock()
	profile, err := b.clonePreferences()
	if err != nil {
		return err
	}
	field := map[string]*string{"style": &profile.Style, "verification": &profile.Testing, "ask": &profile.AskWhen}[l.Section]
	for existing := range strings.SplitSeq(*field, "\n") {
		if strings.EqualFold(strings.TrimSpace(existing), line) {
			return nil
		}
	}
	*field = strings.TrimSpace(strings.TrimSpace(*field) + "\n" + line)
	if len(profile.Style)+len(profile.Testing)+len(profile.AskWhen) > 8192 {
		return errors.New("your profile is full (8 KiB): remove something from it in Clone Me first")
	}
	profile.Revision++
	return b.writeClonePreferences(profile)
}
