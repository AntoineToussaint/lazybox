package runner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

// "Remember?" chips (EXTENSIONS.md, "Learning"). When the person states a
// lasting rule in a message, or corrects an agent with one, a chip under that
// message offers to remember it: for the repository (a pending lesson in the
// Learning inbox, for the nearest AGENTS.md) or for them (an item of Know
// Me), or Dismiss.
//
//   - Detection never delays a send: OfferRememberChip runs after the message
//     is accepted, and the check runs in the background. Only while Lessons or
//     Know Me is on, only for a message the person typed, and only when one of
//     its lines reads like a rule (rememberCue); then one classifier pass
//     through the assistant machinery (workflowAnalysis, on the conversation's
//     own account) picks at most one rule.
//   - Precision over recall: the rule must be one whole line the person wrote
//     (quotedCodingPreferences, the guard Know Me's learning uses, so a
//     qualified rule is never cut), and never what looks like a secret or an
//     identifier. A rule the person already keeps in Know Me, dismissed there
//     or on a chip, or rejected in the Learning inbox is not offered again.
//   - Budget: one check per message, and at most rememberDailyChecks a day.
//   - The chips live in remember-chips.json in the Runner's state, with the
//     conversation they belong to: every window reads them with the session
//     (Session.remember_chips), and they outlive a reload and a restart.

// The states of a chip.
const (
	ChipOffered    = "offered"
	ChipRepository = "repository"
	ChipPersonal   = "personal"
	ChipDismissed  = "dismissed"
)

// The person's choices on a chip (DecideRememberChip).
const (
	ChooseRepository = "repository"
	ChoosePersonal   = "personal"
	ChooseDismiss    = "dismiss"
)

const (
	// rememberDailyChecks bounds the classifier passes in any 24 hours.
	rememberDailyChecks = 30
	// maxRememberChips, maxRememberDismissed and maxRememberChecked bound the
	// state file: the newest are kept.
	maxRememberChips     = 500
	maxRememberDismissed = 500
	maxRememberChecked   = 1000
	// maxRememberLine is the longest line a rule can be (as Know Me's learning).
	maxRememberLine = 240
)

// ErrRememberChip refuses a choice the chip cannot take.
var ErrRememberChip = errors.New("remember chip refused")

// RememberChip is one chip under one of the person's messages.
type RememberChip struct {
	ID           string `json:"id"`
	Conversation string `json:"conversation"`
	Session      string `json:"session"`
	Workspace    string `json:"workspace,omitempty"`
	// Operation is the person's message it is under.
	Operation string `json:"operation"`
	// Turn is the message's journal sequence, when the Runner found it.
	Turn uint64 `json:"turn,omitempty"`
	// Text is the rule: one whole line of the message.
	Text string `json:"text"`
	// Section is where "Just me" files it: style, verification or ask.
	Section string `json:"section"`
	// Target is the nearest AGENTS.md, a workspace path; New when it does
	// not exist yet.
	Target    string `json:"target,omitempty"`
	TargetNew bool   `json:"targetNew,omitempty"`
	Status    string `json:"status"`
	// Lesson is the inbox key of the lesson "This repository" proposed.
	Lesson    string `json:"lesson,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	DecidedAt int64  `json:"decidedAt,omitempty"`
}

type rememberState struct {
	Chips []RememberChip `json:"chips"`
	// Dismissed are the rules dismissed on a chip, folded (fold).
	Dismissed []string `json:"dismissed,omitempty"`
	// Checked are the messages checked, "<conversation>/<operation>", newest last.
	Checked []string `json:"checked,omitempty"`
	// Checks are when each classifier pass ran, Unix milliseconds.
	Checks []int64 `json:"checks,omitempty"`
}

func (b *Bench) rememberPath() string {
	return filepath.Join(b.Config.State, "remember-chips.json")
}

// rememberLocked reads the chips once. Hold rememberMu.
func (b *Bench) rememberLocked() (*rememberState, error) {
	if b.rememberState != nil {
		return b.rememberState, nil
	}
	state := &rememberState{}
	raw, err := os.ReadFile(b.rememberPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err = json.Unmarshal(raw, state); err != nil {
			return nil, fmt.Errorf("the remembered chips are unreadable: %w", err)
		}
	}
	b.rememberState = state
	return state, nil
}

// changeRemember changes the chips and writes them before anyone reads the change.
func (b *Bench) changeRemember(change func(*rememberState) error) error {
	b.rememberMu.Lock()
	defer b.rememberMu.Unlock()
	current, err := b.rememberLocked()
	if err != nil {
		return err
	}
	next := &rememberState{Chips: slices.Clone(current.Chips), Dismissed: slices.Clone(current.Dismissed), Checked: slices.Clone(current.Checked), Checks: slices.Clone(current.Checks)}
	if err = change(next); err != nil {
		return err
	}
	next.Chips = next.Chips[max(0, len(next.Chips)-maxRememberChips):]
	next.Dismissed = next.Dismissed[max(0, len(next.Dismissed)-maxRememberDismissed):]
	next.Checked = next.Checked[max(0, len(next.Checked)-maxRememberChecked):]
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = writeFileAtomic(b.rememberPath(), data); err != nil {
		return err
	}
	b.rememberState = next
	return nil
}

// RememberChips are the chips of a conversation the person has not
// dismissed, oldest first.
func (b *Bench) RememberChips(conversation string) []RememberChip {
	b.rememberMu.Lock()
	defer b.rememberMu.Unlock()
	state, err := b.rememberLocked()
	if err != nil {
		return nil
	}
	var chips []RememberChip
	for _, c := range state.Chips {
		if c.Conversation == conversation && c.Status != ChipDismissed {
			chips = append(chips, c)
		}
	}
	return chips
}

// RememberChoices is what the person can choose on a chip now.
func (b *Bench) RememberChoices(c RememberChip) (repository, personal bool) {
	return c.Target != "" && b.workflowEnabled(power.GrantCompound), b.workflowEnabled(power.GrantClone)
}

// rememberCue is a line that may state a rule: what the classifier is asked
// about. A message with none is never sent to it.
var rememberCue = regexp.MustCompile(`(?i)\b(always|never|don['’]?t|do not|must|mustn['’]?t|should|shouldn['’]?t|prefer|instead of|from now on|going forward|in future|every time|whenever|make sure|avoid|no more|stop using|remember)\b`)

// secretLike is a line that may hold a secret or an identifier: never offered.
var secretLike = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[ _-]?key|credential|private key|bearer|ssh-|BEGIN [A-Z ]*KEY|[A-Za-z0-9+/_=-]{32,}|[0-9a-f]{24,}|[\w.+-]+@[\w-]+\.[\w.]+|https?://[^\s]*@|\b(sk|pk|ghp|gho|ghs|xox[abp])[-_][A-Za-z0-9])`)

// rememberLines are the lines of a message the classifier may quote.
func rememberLines(text string) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && len(line) <= maxRememberLine && rememberCue.MatchString(line) && !secretLike.MatchString(line) {
			lines = append(lines, line)
		}
	}
	return lines
}

// rememberPrompt asks the classifier for at most one lasting rule.
const rememberPrompt = `The supplied excerpt is one message a person just sent to a coding agent. Decide whether it states a lasting rule: an explicit instruction about how work must always, or never, be done from now on (in this repository, or by the person generally), or a correction of the agent that states such a rule. These are not lasting rules: an instruction for the current task only, a question, a plan, anything about one file, one bug or one change, a secret, a credential, a token, an address, a name or an identifier. When unsure, it is not a rule.
Return only a JSON object, no Markdown: {"rules":[{"text":"<one complete line of the message, copied exactly, qualifications and negations included>","section":"style|verification|ask"}]} with at most one rule; section is style for how code is written, verification for how work is checked, ask for decisions the person wants brought to them. Without a lasting rule return {"rules":[]}.`

// OfferRememberChip checks a message the person sent for a lasting rule to
// offer on a chip under it. It returns at once: the check, when there is one
// to make, runs in the background, so a send never waits for it. The channel
// it returns closes when that check is done; nil, there is none.
func (b *Bench) OfferRememberChip(e *Execution, operation, text, source string) <-chan struct{} {
	if e == nil || operation == "" || (source != "" && source != "typed") || agent.IsAssistant(e.Purpose) {
		return nil
	}
	if !b.workflowEnabled(power.GrantCompound) && !b.workflowEnabled(power.GrantClone) {
		return nil
	}
	if len(rememberLines(text)) == 0 {
		return nil
	}
	conversation := conversationOf(e)
	key := conversation + "/" + operation
	// The budget: one check per message, a bounded number a day.
	now := time.Now()
	reserved := false
	err := b.changeRemember(func(state *rememberState) error {
		if slices.Contains(state.Checked, key) {
			return errRememberSkip
		}
		since := now.Add(-24 * time.Hour).UnixMilli()
		state.Checks = slices.DeleteFunc(state.Checks, func(at int64) bool { return at < since })
		if len(state.Checks) >= rememberDailyChecks {
			return errRememberSkip
		}
		state.Checks = append(state.Checks, now.UnixMilli())
		state.Checked = append(state.Checked, key)
		reserved = true
		return nil
	})
	if err != nil || !reserved {
		return nil
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.watchers.Add(1)
	b.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer b.watchers.Done()
		defer close(done)
		if err := b.detectRememberChip(e, operation, text); err != nil && b.ctx.Err() == nil {
			log.Printf("Remember check %s: %v", key, err)
		}
	}()
	return done
}

var errRememberSkip = errors.New("not checked")

// detectRememberChip asks the classifier about one message and offers the
// rule it quotes, if it may.
func (b *Bench) detectRememberChip(e *Execution, operation, text string) error {
	ctx, cancel := context.WithTimeout(b.ctx, 2*time.Minute)
	defer cancel()
	evidence := fmt.Sprintf("Conversation %s\nuser: %s\n", conversationOf(e), text)
	reply, _, err := b.workflowAnalysis(ctx, e, evidence, rememberPrompt)
	if err != nil {
		return err
	}
	var result struct {
		Rules []struct{ Text, Section string }
	}
	raw := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(reply), "```json"), "```"), "```"))
	if err = json.Unmarshal([]byte(raw), &result); err != nil {
		return fmt.Errorf("the classifier's reply is unreadable: %w", err)
	}
	var proposed []CloneSuggestion
	for _, r := range result.Rules[:min(1, len(result.Rules))] {
		section := r.Section
		if !slices.Contains(artifacts.PersonalSections, section) {
			section = "style"
		}
		proposed = append(proposed, CloneSuggestion{Text: r.Text, Section: section})
	}
	// Only a whole line the person wrote, that reads like a rule and holds no secret.
	quoted := b.quotedCodingPreferences(proposed, []sentWords{{e, strings.Join(rememberLines(text), "\n")}})
	if len(quoted) == 0 {
		return nil
	}
	rule := quoted[0]
	if !b.workflowEnabled(power.GrantCompound) && !b.workflowEnabled(power.GrantClone) {
		return nil
	}
	if b.rememberedAlready(rule.Text, rule.Section) {
		return nil
	}
	chip := RememberChip{Conversation: conversationOf(e), Session: e.ID, Workspace: e.CollectionID, Operation: operation, Text: rule.Text, Section: rule.Section, Status: ChipOffered, CreatedAt: time.Now().UnixMilli()}
	sum := sha256.Sum256([]byte(chip.Conversation + "\x00" + operation + "\x00" + fold(rule.Text)))
	chip.ID = "rc-" + hex.EncodeToString(sum[:10])
	chip.Turn = b.messageTurn(ctx, e, operation)
	chip.Target, chip.TargetNew = b.nearestInstructions(ctx, e, text)
	if fingerprinted(b, artifacts.LessonProposal{Scope: artifacts.ScopeRepository, Target: &artifacts.LessonTarget{Path: chip.Target}, Edit: artifacts.LessonEdit{Text: rememberEdit(rule.Text)}}) {
		return nil
	}
	return b.changeRemember(func(state *rememberState) error {
		// Dismissed on a chip, or offered in this conversation already.
		if slices.Contains(state.Dismissed, fold(chip.Text)) || slices.ContainsFunc(state.Chips, func(c RememberChip) bool {
			return c.ID == chip.ID || (c.Conversation == chip.Conversation && fold(c.Text) == fold(chip.Text))
		}) {
			return nil
		}
		state.Chips = append(state.Chips, chip)
		return nil
	})
}

// rememberedAlready: the person keeps the rule in Know Me or dismissed it
// there, or rejected it in the Learning inbox. (A rule dismissed on a chip is
// refused where the chip is stored.)
func (b *Bench) rememberedAlready(text, section string) bool {
	b.cloneMu.Lock()
	profile, err := b.clonePreferences()
	b.cloneMu.Unlock()
	if err == nil && profile.proposed(text) {
		return true
	}
	return fingerprinted(b, artifacts.LessonProposal{Scope: artifacts.ScopePersonal, Section: section, Edit: artifacts.LessonEdit{Text: text}})
}

// fingerprinted: the person rejected this lesson in the Learning inbox.
func fingerprinted(b *Bench, p artifacts.LessonProposal) bool {
	if p.Scope == artifacts.ScopeRepository && p.Target.Path == "" {
		return false
	}
	state, err := b.lessonDecisionsSnapshot()
	if err != nil {
		return false
	}
	_, rejected := state.Rejected[fingerprintOf(p)]
	return rejected
}

// rememberEdit is the line "This repository" adds to AGENTS.md.
func rememberEdit(text string) string { return "- " + text }

// messageTurn is the journal sequence of the person's message operation in
// e's timeline, or 0 when it is not in the newest page.
func (b *Bench) messageTurn(ctx context.Context, e *Execution, operation string) uint64 {
	timeline, err := b.OpenTimeline(e.ID)
	if err != nil {
		return 0
	}
	records, _, _, err := timeline.Page(0, 0, 64<<10)
	if err != nil {
		return 0
	}
	for _, r := range slices.Backward(records) {
		if ctx.Err() != nil {
			return 0
		}
		if turnStart(r.Value) && operationOf(r) == operation {
			return r.Sequence
		}
	}
	return 0
}

func operationOf(r journal.Record) string {
	var event struct {
		OperationID string `json:"operationId"`
	}
	_ = json.Unmarshal(r.Value, &event)
	return event.OperationID
}

// nearestInstructions is the AGENTS.md a repository rule of e's conversation
// belongs in: in the repository the conversation works in (the one its
// directory is in; at a workspace's root, the one the message names, or the
// first), the nearest one from its directory up to the repository's root,
// or the root's, new. "" without a workspace.
func (b *Bench) nearestInstructions(ctx context.Context, e *Execution, text string) (string, bool) {
	if e.CollectionID == "" || b.Collections == nil {
		return "", false
	}
	ws, err := b.Collections.Get(e.CollectionID)
	if err != nil || len(ws.Members) == 0 {
		return "", false
	}
	relative := ""
	if rel, err := filepath.Rel(ws.Root, e.Cwd); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		relative = filepath.ToSlash(rel)
	}
	folder := func(m int) string {
		if rel, err := filepath.Rel(ws.Root, ws.Members[m].Path); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
		return ws.Members[m].Name
	}
	member := -1
	for m := range ws.Members {
		if f := folder(m); relative == f || strings.HasPrefix(relative, f+"/") {
			member = m
		}
	}
	if member < 0 {
		member = 0
		for m := range ws.Members {
			if strings.Contains(text, folder(m)+"/") {
				member = m
				break
			}
		}
		relative = folder(member)
	}
	root := folder(member)
	for dir := relative; ; dir = path.Dir(dir) {
		candidate := path.Join(dir, "AGENTS.md")
		if doc, err := b.Collections.ReadFile(ctx, e.CollectionID, candidate); err == nil && !doc.Directory && !doc.Binary {
			return candidate, false
		}
		if dir == root || dir == "." || !strings.HasPrefix(dir, root+"/") {
			break
		}
	}
	return path.Join(root, "AGENTS.md"), true
}

// DecideRememberChip takes the person's choice on a chip: repository
// proposes the rule as a pending lesson for the nearest AGENTS.md, in the
// Learning inbox, with the message as its evidence; personal adds it to Know
// Me through AddPersonalLesson; dismiss hides it and remembers that, so the
// rule is not offered again. A chip is decided once.
func (b *Bench) DecideRememberChip(ctx context.Context, id, choice string) (RememberChip, error) {
	chip, err := b.rememberChip(id)
	if err != nil {
		return RememberChip{}, err
	}
	status := map[string]string{ChooseRepository: ChipRepository, ChoosePersonal: ChipPersonal, ChooseDismiss: ChipDismissed}[choice]
	switch {
	case status == "":
		return RememberChip{}, fmt.Errorf("%w: choose repository, personal or dismiss, not %q", ErrRememberChip, choice)
	case chip.Status == status:
		return chip, nil
	case chip.Status != ChipOffered:
		return RememberChip{}, fmt.Errorf("%w: this rule was already %s", ErrRememberChip, map[string]string{ChipRepository: "proposed for the repository", ChipPersonal: "added to Know Me", ChipDismissed: "dismissed"}[chip.Status])
	}
	evidence := []artifacts.LessonEvidence{{Quote: chip.Text, Conversation: chip.Conversation, Turn: chip.Turn}}
	lesson := ""
	switch choice {
	case ChooseRepository:
		if err := b.lessonsOn(); err != nil {
			return RememberChip{}, err
		}
		if chip.Target == "" || chip.Workspace == "" {
			return RememberChip{}, fmt.Errorf("%w: this conversation is not in a repository; choose Just me", ErrRememberChip)
		}
		doc := artifacts.Lessons{Schema: artifacts.LessonsSchema, Outcome: artifacts.LessonsProposed, Summary: "A rule you asked to remember for the repository, from your message.", Proposals: []artifacts.LessonProposal{{
			ID: "remember", Title: clip(chip.Text, 120), Scope: artifacts.ScopeRepository, Target: &artifacts.LessonTarget{Path: chip.Target, New: chip.TargetNew},
			Edit: artifacts.LessonEdit{Text: rememberEdit(chip.Text)}, Rationale: "You stated it as a lasting rule and chose This repository under your message.", Evidence: evidence,
		}}}
		report := archiveArtifactID("remember/" + chip.ID)
		title := lessonTitle(b.lessonSubject(ctx, chip.Workspace, chip.Session))
		if _, err := b.Artifacts.PublishLessons(chip.Workspace, report, title, doc, artifacts.Source{Kind: "edit", SessionID: chip.Session, ConversationID: chip.Conversation, TurnID: "completed"}); err != nil {
			return RememberChip{}, err
		}
		lesson = chip.Workspace + "/" + report + "/remember"
	case ChoosePersonal:
		if err := b.AddPersonalLesson(ctx, PersonalLesson{Section: chip.Section, Text: chip.Text, Title: clip(chip.Text, 120), Evidence: evidence, Source: chip.Workspace + "/remember/" + chip.ID}); err != nil {
			return RememberChip{}, err
		}
	}
	err = b.changeRemember(func(state *rememberState) error {
		i := slices.IndexFunc(state.Chips, func(c RememberChip) bool { return c.ID == id })
		if i < 0 {
			return fmt.Errorf("%w: no chip %q", ErrRememberChip, id)
		}
		state.Chips[i].Status, state.Chips[i].Lesson, state.Chips[i].DecidedAt = status, lesson, time.Now().UnixMilli()
		chip = state.Chips[i]
		if status == ChipDismissed && !slices.Contains(state.Dismissed, fold(chip.Text)) {
			state.Dismissed = append(state.Dismissed, fold(chip.Text))
		}
		return nil
	})
	return chip, err
}

func (b *Bench) rememberChip(id string) (RememberChip, error) {
	b.rememberMu.Lock()
	defer b.rememberMu.Unlock()
	state, err := b.rememberLocked()
	if err != nil {
		return RememberChip{}, err
	}
	for _, c := range state.Chips {
		if c.ID == id {
			return c, nil
		}
	}
	return RememberChip{}, fmt.Errorf("%w: no chip %q", ErrRememberChip, id)
}
