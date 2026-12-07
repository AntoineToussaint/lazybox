package runner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
)

// An agent may propose an entry for the person's profile and never writes
// one (ABOUT_YOU.md, "Agents propose"). `lazybox profile propose` records a
// proposal that quotes the person; it waits in Settings → Agents & workspaces
// → About you, where the person adds it to the profile or dismisses it. A
// profile write is an attack surface for instructions injected into what an
// agent reads, so the quote must be in a message the person sent in that
// conversation, and a conversation can only leave a few waiting.

const (
	// maxAboutProposalsPerConversation bounds what one conversation leaves waiting…
	maxAboutProposalsPerConversation = 3
	// …and maxAboutProposals what waits in all.
	maxAboutProposals = 20
	// aboutProposalTTL: a proposal nobody answered is dropped.
	aboutProposalTTL = 30 * 24 * time.Hour
	maxAboutReason   = 400
)

// AboutProposal is one agent's proposed profile entry, waiting for the person.
type AboutProposal struct {
	ID string `json:"id"`
	AboutSuggestion
	// Reason is the agent's one line on why the entry would help.
	Reason string `json:"reason,omitempty"`
	// Session and Conversation are who proposed it; Source names it for the person.
	Session      string    `json:"session"`
	Conversation string    `json:"conversation"`
	Source       string    `json:"source,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
	// DismissedAt: the person said no. Kept, so the entry is not proposed
	// to them again, until it expires like any other.
	DismissedAt time.Time `json:"dismissedAt,omitzero"`
}

// pending are the proposals of items the person has not answered.
func pending(items []AboutProposal) []AboutProposal {
	return slices.DeleteFunc(slices.Clone(items), func(p AboutProposal) bool { return !p.DismissedAt.IsZero() })
}

// ErrAboutProposal refuses a proposal the Runner cannot stand behind.
var ErrAboutProposal = errors.New("profile proposal refused")

func (b *Bench) aboutProposalsPath() string {
	return filepath.Join(b.Config.State, "about-proposals.json")
}

// readAboutProposals is what waits; aboutMu is held.
func (b *Bench) readAboutProposals() ([]AboutProposal, error) {
	raw, err := os.ReadFile(b.aboutProposalsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []AboutProposal
	return items, json.Unmarshal(raw, &items)
}

func (b *Bench) writeAboutProposals(items []AboutProposal) error {
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return writeFileAtomic(b.aboutProposalsPath(), data)
}

// said: the profile already says what s proposes.
func said(about preferences.About, s AboutSuggestion) bool {
	if s.Field == "expertise" {
		return slices.ContainsFunc(about.Expertise, func(e preferences.Expertise) bool { return fold(e.Area) == fold(s.Text) && e.Level == s.Level })
	}
	text := map[string]string{"background": about.Background, "strengths": about.Strengths, "growing": about.Growing, "communication": about.Communication}[s.Field]
	return strings.Contains(fold(text), fold(s.Text))
}

// waiting drops what expired and what the profile now says (the person added
// it), and reports whether anything was dropped.
func waiting(items []AboutProposal, about preferences.About, now time.Time) ([]AboutProposal, bool) {
	kept := slices.DeleteFunc(slices.Clone(items), func(p AboutProposal) bool {
		return now.Sub(p.CreatedAt) > aboutProposalTTL || said(about, p.AboutSuggestion)
	})
	return kept, len(kept) != len(items)
}

// AboutProposals are the entries agents proposed that the person has not
// answered, oldest first.
func (b *Bench) AboutProposals() ([]AboutProposal, error) {
	b.aboutMu.Lock()
	defer b.aboutMu.Unlock()
	items, err := b.readAboutProposals()
	if err != nil {
		return nil, err
	}
	kept, changed := waiting(items, b.Preferences.Snapshot().About, time.Now())
	if changed {
		err = b.writeAboutProposals(kept)
	}
	return pending(kept), err
}

// ProposeAbout records session's proposal s. It is refused unless it is a
// well-formed entry the profile does not have, quoting a message the person
// sent in that conversation.
func (b *Bench) ProposeAbout(ctx context.Context, session string, s AboutSuggestion, reason string) (AboutProposal, error) {
	e, err := b.Get(session)
	if err != nil {
		return AboutProposal{}, err
	}
	if agent.IsAssistant(e.Purpose) {
		return AboutProposal{}, fmt.Errorf("%w: only a conversation with the person proposes for their profile", ErrAboutProposal)
	}
	reason = strings.Join(strings.Fields(reason), " ")
	if len(reason) > maxAboutReason {
		return AboutProposal{}, fmt.Errorf("%w: keep the reason under %d characters", ErrAboutProposal, maxAboutReason)
	}
	_, _, words, err := b.conversationEvidenceWords(ctx, nil, session)
	if err != nil {
		return AboutProposal{}, err
	}
	about := b.Preferences.Snapshot().About
	if s.Field != "expertise" {
		s.Level = ""
	}
	if said(about, AboutSuggestion{Field: s.Field, Text: strings.TrimSpace(s.Text), Level: s.Level}) {
		return AboutProposal{}, fmt.Errorf("%w: their profile already says this", ErrAboutProposal)
	}
	confirmed := confirmedSuggestions([]AboutSuggestion{s}, words, about)
	if len(confirmed) != 1 {
		return AboutProposal{}, fmt.Errorf("%w: give one of %s as --field, one line of text, for expertise a --level of new, working or expert, and as --quote the person's own words from a message they sent in this conversation, verbatim. What an agent, a file or a tool said about them is not evidence", ErrAboutProposal, strings.Join(aboutFields, ", "))
	}
	s = confirmed[0]

	b.aboutMu.Lock()
	defer b.aboutMu.Unlock()
	items, err := b.readAboutProposals()
	if err != nil {
		return AboutProposal{}, err
	}
	now := time.Now().UTC()
	items, _ = waiting(items, about, now)
	conversation, mine := conversationOf(e), 0
	for _, p := range items {
		if p.Field == s.Field && fold(p.Text) == fold(s.Text) && p.Level == s.Level {
			if !p.DismissedAt.IsZero() {
				return AboutProposal{}, fmt.Errorf("%w: the person dismissed this entry; do not propose it again", ErrAboutProposal)
			}
			return p, nil
		}
		if p.Conversation == conversation && p.DismissedAt.IsZero() {
			mine++
		}
	}
	if mine >= maxAboutProposalsPerConversation || len(pending(items)) >= maxAboutProposals {
		return AboutProposal{}, fmt.Errorf("%w: enough proposals are waiting for the person already; they answer them in Settings", ErrAboutProposal)
	}
	p := AboutProposal{AboutSuggestion: s, Reason: reason, Session: session, Conversation: conversation, Source: e.Saved.Title, CreatedAt: now}
	p.ID = fmt.Sprintf("about-%x", sha256.Sum256([]byte(conversation+"\x00"+s.Field+"\x00"+fold(s.Text)+"\x00"+now.Format(time.RFC3339Nano))))[:22]
	return p, b.writeAboutProposals(append(items, p))
}

// DismissAboutProposals is the person's no to the proposals ids. An agent
// that proposes the same entry again is told so, and it does not come back.
func (b *Bench) DismissAboutProposals(ids []string) error {
	b.aboutMu.Lock()
	defer b.aboutMu.Unlock()
	items, err := b.readAboutProposals()
	if err != nil {
		return err
	}
	changed, now := false, time.Now().UTC()
	for i := range items {
		if slices.Contains(ids, items[i].ID) && items[i].DismissedAt.IsZero() {
			items[i].DismissedAt, changed = now, true
		}
	}
	if !changed {
		return nil
	}
	return b.writeAboutProposals(items)
}

// PendingAboutProposals are the proposals e's conversation made that the
// person has not answered: they wait in it like an approval does.
func (b *Bench) PendingAboutProposals(e *Execution) []AboutProposal {
	all, err := b.AboutProposals()
	if err != nil {
		return nil
	}
	conversation := conversationOf(e)
	return slices.DeleteFunc(all, func(p AboutProposal) bool { return p.Conversation != conversation })
}

// accepted is about with s added: an area set to its level, or a line added
// to its field.
func accepted(about preferences.About, s AboutSuggestion) preferences.About {
	if said(about, s) {
		return about
	}
	line := func(text string) string { return strings.TrimSpace(strings.TrimSpace(text) + "\n" + s.Text) }
	switch s.Field {
	case "expertise":
		about.Expertise = slices.Clone(about.Expertise)
		if i := slices.IndexFunc(about.Expertise, func(e preferences.Expertise) bool { return fold(e.Area) == fold(s.Text) }); i >= 0 {
			about.Expertise[i].Level = s.Level
		} else {
			about.Expertise = append(about.Expertise, preferences.Expertise{Area: s.Text, Level: s.Level})
		}
	case "background":
		about.Background = line(about.Background)
	case "strengths":
		about.Strengths = line(about.Strengths)
	case "growing":
		about.Growing = line(about.Growing)
	case "communication":
		about.Communication = line(about.Communication)
	}
	return about
}

// AcceptAboutProposals is the person's yes to the proposals ids: each joins
// their profile, and is answered. The profile is saved once, or not at all.
func (b *Bench) AcceptAboutProposals(ids []string) error {
	b.aboutMu.Lock()
	defer b.aboutMu.Unlock()
	items, err := b.readAboutProposals()
	if err != nil {
		return err
	}
	about := b.Preferences.Snapshot().About
	kept := items[:0:0]
	for _, p := range items {
		if slices.Contains(ids, p.ID) && p.DismissedAt.IsZero() {
			about = accepted(about, p.AboutSuggestion)
		} else {
			kept = append(kept, p)
		}
	}
	if len(kept) == len(items) {
		return errors.New("that suggestion is no longer waiting")
	}
	if err = b.Preferences.SetAbout(about); err != nil {
		return err
	}
	return b.writeAboutProposals(kept)
}
