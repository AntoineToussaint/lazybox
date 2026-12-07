package runner

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Know Me (the clone-me extension, its id kept so installs and approvals keep
// working) holds the person's coding preferences as items, one line each, in
// three sections. Its state file is clone-preferences.json, as before.

// KnowMe is the name a person sees, in the conversation ("Answered by Know
// Me") and in what the Runner says.
const KnowMe = "Know Me"

// The sections of Know Me's preferences, and how a briefing labels each.
const (
	SectionStyle   = "style"
	SectionTesting = "testing"
	SectionAskWhen = "ask_when"
)

// Where a preference came from.
const (
	SourceWritten = "written"
	SourceLearned = "learned"
)

var cloneSections = []struct{ id, label string }{
	{SectionStyle, "Coding style"},
	{SectionTesting, "Verification"},
	{SectionAskWhen, "Ask me when"},
}

func validSection(section string) bool {
	return slices.ContainsFunc(cloneSections, func(s struct{ id, label string }) bool { return s.id == section })
}

func sectionLabel(section string) string {
	for _, s := range cloneSections {
		if s.id == section {
			return s.label
		}
	}
	return section
}

// ClonePreference is one preference: one line of one section, and where it
// came from.
type ClonePreference struct {
	ID      string `json:"id"`
	Section string `json:"section"`
	Text    string `json:"text"`
	Source  string `json:"source"`
	// The conversation a learned one came from, when known.
	Workspace    string `json:"workspace,omitempty"`
	Session      string `json:"session,omitempty"`
	Conversation string `json:"conversation,omitempty"`
	Title        string `json:"title,omitempty"`
	// Unix milliseconds; 0 for one migrated from text.
	AddedAt int64 `json:"addedAt,omitempty"`
}

// CloneSuggestion is a preference learning proposes: a line the person wrote,
// the section the model files it under, and the conversation it came from.
type CloneSuggestion struct {
	Text, Section                           string
	Workspace, Session, Conversation, Title string
}

// CloneQuestion is a question learning asks, with the section the model
// proposes for its answer.
type CloneQuestion struct{ Question, Section string }

// cloneLines are the lines of a section's text as an older Runner or client
// saved it: every line that is not blank, as written.
func cloneLines(text string) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// migratedID names the n-th line with text in section: the same on every
// read, so a migration that is not saved yet still has stable items.
func migratedID(section, text string, n int) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%d", section, text, n))
	return "m-" + hex.EncodeToString(sum[:8])
}

func newPreferenceID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "p-" + hex.EncodeToString(b[:])
}

// itemsFromText is section's text as items: each line keeps the item of
// existing that has its words (and so where it came from), and a new line is
// one the person wrote.
func itemsFromText(section, text string, existing []ClonePreference) []ClonePreference {
	used := map[string]bool{}
	var out []ClonePreference
	for n, line := range cloneLines(text) {
		i := slices.IndexFunc(existing, func(p ClonePreference) bool {
			return p.Section == section && p.Text == line && !used[p.ID]
		})
		if i >= 0 {
			used[existing[i].ID] = true
			out = append(out, existing[i])
			continue
		}
		out = append(out, ClonePreference{ID: migratedID(section, line, n), Section: section, Text: line, Source: SourceWritten})
	}
	return out
}

// sectionText is section as one text, a line per item: what an older client
// reads, and what a briefing says.
func (p CloneProfile) sectionText(section string) string {
	var lines []string
	for _, item := range p.Items {
		if item.Section == section {
			lines = append(lines, item.Text)
		}
	}
	return strings.Join(lines, "\n")
}

// migrate makes the items of a profile saved as text (an older Runner wrote
// only Style, Testing and AskWhen), and the text of the items: nothing is
// lost, and the briefing says the same.
func (p *CloneProfile) migrate() {
	if p.Items == nil {
		for _, s := range cloneSections {
			p.Items = append(p.Items, itemsFromText(s.id, p.legacyText(s.id), nil)...)
		}
	}
	p.Style, p.Testing, p.AskWhen = p.sectionText(SectionStyle), p.sectionText(SectionTesting), p.sectionText(SectionAskWhen)
}

func (p CloneProfile) legacyText(section string) string {
	switch section {
	case SectionStyle:
		return p.Style
	case SectionTesting:
		return p.Testing
	}
	return p.AskWhen
}

// checkedItems is what a save may keep of items: known sections, one line
// each, unique ids; when an item was added is the Runner's.
func checkedItems(items []ClonePreference, current []ClonePreference, now time.Time) ([]ClonePreference, error) {
	out := []ClonePreference{}
	seen := map[string]bool{}
	size := 0
	for _, item := range items {
		item.Text = strings.TrimSpace(item.Text)
		switch {
		case !validSection(item.Section):
			return nil, fmt.Errorf("there is no section %q", item.Section)
		case item.Text == "":
			continue
		case strings.ContainsAny(item.Text, "\r\n"):
			return nil, errors.New("a preference is one line")
		}
		if item.Source != SourceLearned {
			item.Source = SourceWritten
			item.Workspace, item.Session, item.Conversation, item.Title = "", "", "", ""
		}
		if item.ID == "" || seen[item.ID] {
			item.ID = newPreferenceID()
		}
		seen[item.ID] = true
		item.AddedAt = now.UnixMilli()
		if i := slices.IndexFunc(current, func(p ClonePreference) bool { return p.ID == item.ID }); i >= 0 {
			item.AddedAt = current[i].AddedAt
		}
		size += len(item.Text)
		out = append(out, item)
	}
	if size > 8192 {
		return nil, errors.New("use up to 8 KiB of profile text")
	}
	return out, nil
}

// CloneActivity is one routine question Know Me answered for the person, or
// left to them, and why.
type CloneActivity struct {
	ID            string `json:"id"`
	At            int64  `json:"at"`
	Workspace     string `json:"workspace,omitempty"`
	WorkspaceName string `json:"workspaceName,omitempty"`
	Session       string `json:"session,omitempty"`
	Conversation  string `json:"conversation,omitempty"`
	Title         string `json:"title,omitempty"`
	Question      string `json:"question"`
	Answer        string `json:"answer,omitempty"`
	Declined      bool   `json:"declined,omitempty"`
	Reason        string `json:"reason"`
	PreferenceID  string `json:"preferenceId,omitempty"`
	RememberedID  string `json:"rememberedId,omitempty"`
}

// maxCloneActivity bounds the log: the newest entries are kept.
const maxCloneActivity = 200

func (b *Bench) cloneActivityPath() string {
	return filepath.Join(b.Config.State, "clone-activity.json")
}

// readCloneActivity is the log, oldest first. The caller holds cloneMu.
func (b *Bench) readCloneActivity() ([]CloneActivity, error) {
	var log struct{ Entries []CloneActivity }
	raw, err := os.ReadFile(b.cloneActivityPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(raw, &log)
	return log.Entries, err
}

// CloneActivity is Know Me's answer log, newest first.
func (b *Bench) CloneActivity() ([]CloneActivity, error) {
	b.cloneMu.Lock()
	entries, err := b.readCloneActivity()
	b.cloneMu.Unlock()
	slices.Reverse(entries)
	return entries, err
}

// clip keeps a logged text to one bounded line.
func clip(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > limit {
		text = strings.ToValidUTF8(text[:limit], "") + "…"
	}
	return text
}

// recordCloneActivity adds one entry to the log, durable in the Runner's
// state and bounded to the newest maxCloneActivity.
func (b *Bench) recordCloneActivity(e *Execution, a CloneActivity) {
	a.At = time.Now().UnixMilli()
	a.Question, a.Answer, a.Reason = clip(a.Question, 500), clip(a.Answer, 500), clip(a.Reason, 500)
	if e != nil {
		a.Workspace, a.Session, a.Conversation = e.CollectionID, e.ID, conversationOf(e)
		if ref := b.workspaceRef(e.CollectionID); ref != nil {
			a.WorkspaceName = ref.Name
		}
		a.Title = b.cloneConversationTitle(e)
	}
	b.cloneMu.Lock()
	defer b.cloneMu.Unlock()
	entries, err := b.readCloneActivity()
	if err != nil {
		entries = nil
	}
	entries = append(entries, a)
	if len(entries) > maxCloneActivity {
		entries = entries[len(entries)-maxCloneActivity:]
	}
	data, err := json.Marshal(struct{ Entries []CloneActivity }{entries})
	if err == nil {
		_ = writeFileAtomic(b.cloneActivityPath(), data)
	}
}

// cloneConversationTitle is what the person calls e's conversation.
func (b *Bench) cloneConversationTitle(e *Execution) string {
	if b.History != nil {
		if record, err := b.History.Get(context.Background(), e.ID); err == nil {
			if title := firstOf(record.DisplayTitle, record.UserTitle, record.Title); title != "" {
				return title
			}
		}
	}
	return firstOf(e.Saved.DisplayTitle, e.Engine.Snapshot().Title, e.Saved.Title)
}

// declineReason is the model's reason for leaving a question to the person
// ("ASK: it is about deployment"), or a plain one when it gave none.
func declineReason(reply string) (string, bool) {
	if reply != "ASK" && !strings.HasPrefix(reply, "ASK:") && !strings.HasPrefix(reply, "ASK ") && !strings.HasPrefix(reply, "ASK -") {
		return "", false
	}
	reason := strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(reply, "ASK"), ":-— "))
	if reason == "" {
		reason = "It was not sure your preference applies here."
	}
	return reason, true
}
