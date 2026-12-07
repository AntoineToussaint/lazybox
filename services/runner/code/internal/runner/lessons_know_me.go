package runner

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
)

// PersonalLesson is a lesson about the person, not a repository: a lasting
// preference they stated in their own words, with its evidence. The Learning
// inbox's "Add to Know Me" files it (AddLessonToKnowMe), and so does a
// conversation's "Remember?" chip (remember_chips.go) when the person
// chooses "Just me".
type PersonalLesson struct {
	// Section is where it joins the profile: style, verification or ask
	// (artifacts.PersonalSections).
	Section string
	// Text is the lesson, as the person accepted it.
	Text  string
	Title string
	// Evidence is the quotes and conversations it came from.
	Evidence []artifacts.LessonEvidence
	// Source names where it was decided: "<workspace>/<report>/<proposal id>"
	// in the inbox, "<workspace>/remember/<chip id>" for a chip.
	Source string
}

// knowMeSection is the Know Me section a lesson's section joins.
var knowMeSection = map[string]string{"style": SectionStyle, "verification": SectionTesting, "ask": SectionAskWhen}

// AddPersonalLesson is THE seam between Lessons and the person's profile:
// the one place a personal lesson is filed.
//
// It adds the lesson as an item of Know Me's profile (know_me.go) in its
// section (style to Style, verification to Verification, ask to Ask me
// about), as learned: its origin is the conversation its first piece of
// evidence quotes and the workspace its Source names, so the Know Me page
// says "Learned from <conversation>" and opens it. It saves under the same
// lock, limit and revision as a save on the Know Me page, so a page that is
// open sees the profile changed. An item that already says it is not added
// twice.
func (b *Bench) AddPersonalLesson(_ context.Context, l PersonalLesson) error {
	if !b.workflowEnabled(power.GrantClone) {
		return errors.New("turn on Know Me first: Settings → Extensions")
	}
	line := strings.Join(strings.Fields(l.Text), " ")
	section, known := knowMeSection[l.Section]
	if line == "" || !known {
		return errors.New("a personal lesson needs text and a section: style, verification or ask")
	}
	item := ClonePreference{ID: newPreferenceID(), Section: section, Text: line, Source: SourceLearned, AddedAt: time.Now().UnixMilli()}
	item.Workspace, _, _ = strings.Cut(l.Source, "/")
	if len(l.Evidence) > 0 {
		item.Conversation = l.Evidence[0].Conversation
		if e, err := b.Get(item.Conversation); err == nil {
			item.Session, item.Title = e.ID, b.cloneConversationTitle(e)
			if item.Workspace == "" {
				item.Workspace = e.CollectionID
			}
		}
	}
	b.cloneMu.Lock()
	defer b.cloneMu.Unlock()
	profile, err := b.clonePreferences()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(profile.Items, func(p ClonePreference) bool { return fold(p.Text) == fold(line) }) {
		return nil
	}
	size := len(line)
	for _, p := range profile.Items {
		size += len(p.Text)
	}
	if size > 8192 {
		return errors.New("your profile is full (8 KiB): remove something from it on the Know Me page first")
	}
	profile.Items = append(profile.Items, item)
	profile.migrate()
	profile.Revision++
	return b.writeClonePreferences(profile)
}
