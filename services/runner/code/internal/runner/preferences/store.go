// Package preferences owns mutable Runner preferences. It never edits provider
// configuration, credential stores, or settings of an already-running attempt.
package preferences

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/telemetry"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const DefaultContext = "You are running inside Lazybox. The Runner owns your execution; closing a chat window does not stop your work. A workspace may contain several repository worktrees shared by multiple conversations. Use the supplied workspace facts to locate repositories, read their applicable agent instructions, and respect the resolved work policies. Keep changes scoped to the requested task and report what you verified. Lazybox displays tool approvals and managed command output; use the exposed tools rather than inventing UI actions."

type Data struct {
	Developer     Developer          `json:"developer"`
	Revision      uint64             `json:"revision"`
	Naming        string             `json:"naming"`
	Permission    string             `json:"permission"`
	Context       string             `json:"context"`
	ClaudeContext string             `json:"claudeContext"`
	CodexContext  string             `json:"codexContext"`
	Prices        telemetry.RateCard `json:"prices"`
	// ProcessBackend hosts new agents, commands and terminals: "sessionhost" or
	// "tmux"; "" keeps the Runner configuration's.
	ProcessBackend string `json:"processBackend,omitempty"`
	// RotationExcluded lists subscriptions left out of automatic switching.
	RotationExcluded []string `json:"rotationExcluded,omitempty"`
	// ClaudeAIConnectors lets new Claude sessions load the person's claude.ai
	// connectors. Off by default, so documents stay in Lazybox artifacts.
	ClaudeAIConnectors bool `json:"claudeAiConnectors,omitempty"`
	// PlainTitles keeps conversations titled by their first message: no
	// title is generated after the first turn. Off by default.
	PlainTitles bool `json:"plainTitles,omitempty"`
	// StructuredMemory selects local task matching for open and new coding sessions.
	StructuredMemory string `json:"structuredMemory,omitempty"`
	// MemoryEpoch invalidates private task attachments across a Runner restart.
	// Only commit sets this field. A settings client cannot reset it.
	MemoryEpoch uint64 `json:"memoryEpoch,omitempty"`
	// IgnoreLocalMCP gives agents only the MCP servers kept in Lazybox, not
	// the ones of the person's own Claude Code and Codex configuration. Off
	// by default.
	IgnoreLocalMCP bool `json:"ignoreLocalMcpServers,omitempty"`
	// ClaudeSubscriptionSignIn lets Lazybox offer a Claude subscription
	// sign-in and run conversations on the subscriptions saved that way. Off
	// by default (CLAUDE_COMPLIANCE.md).
	ClaudeSubscriptionSignIn bool `json:"claudeSubscriptionSignIn,omitempty"`
	// ClaudeSignInCarriedOver: the migration turned ClaudeSubscriptionSignIn on
	// because Claude subscriptions were already saved in Lazybox.
	ClaudeSignInCarriedOver bool `json:"claudeSignInCarriedOver,omitempty"`
	// Notices are one-time notices not dismissed yet, by id.
	Notices []string `json:"notices,omitempty"`
	// Migration is the last one-time migration of these settings that ran.
	Migration int `json:"migration,omitempty"`

	// Review is agent review (GITHUB.md, "Agent review").
	Review Review `json:"review,omitzero"`

	// About is the person agents work for (ABOUT_YOU.md): every new
	// coding agent is told it, and running ones hear a change.
	About About `json:"about,omitzero"`

	// SkillSources are the directories of Agent Skills the person takes
	// skills from, and the skills chosen in each (SKILLS.md). New agents
	// get them; nothing is chosen by default.
	SkillSources []SkillSource `json:"skillSources,omitempty"`
}

// SkillSource is a directory of Agent Skills someone else maintains, such as
// a checkout of a team's shared skills, and the skills the person chose.
type SkillSource struct {
	// Path is absolute, on the Runner's computer.
	Path string `json:"path"`
	// Skills names the chosen skills, each a directory of the source.
	Skills []string `json:"skills,omitempty"`
}

// MaxSkillSources bounds the sources; MaxSourceSkills the skills chosen in one.
const (
	MaxSkillSources = 16
	MaxSourceSkills = 128
)

func validateSkillSources(sources []SkillSource) error {
	if len(sources) > MaxSkillSources {
		return fmt.Errorf("keep at most %d skill sources", MaxSkillSources)
	}
	seen := map[string]bool{}
	for _, source := range sources {
		if !filepath.IsAbs(source.Path) || filepath.Clean(source.Path) != source.Path || len(source.Path) > 1024 || strings.ContainsAny(source.Path, "\r\n\x00") {
			return errors.New("give a skill source as the full path of its directory")
		}
		if seen[source.Path] {
			return fmt.Errorf("%s is listed twice", source.Path)
		}
		seen[source.Path] = true
		if len(source.Skills) > MaxSourceSkills {
			return fmt.Errorf("choose at most %d skills in one source", MaxSourceSkills)
		}
		for _, name := range source.Skills {
			// A skill is a directory of its source, never a path.
			if name == "" || len(name) > 128 || strings.HasPrefix(name, ".") || name == "synced" || strings.ContainsAny(name, "/\\\r\n\x00") {
				return fmt.Errorf("%q is not the name of a skill", name)
			}
		}
	}
	return nil
}

// About describes the person, not the agent: who they are, what they know
// well and less well, and how they want to be spoken to. Agents calibrate to
// it; it never grants a permission or lowers the standard of their work.
type About struct {
	Background    string      `json:"background,omitempty"`
	Expertise     []Expertise `json:"expertise,omitempty"`
	Strengths     string      `json:"strengths,omitempty"`
	Growing       string      `json:"growing,omitempty"`
	Communication string      `json:"communication,omitempty"`
	// ReviewedAt is when the person last changed the profile or confirmed it
	// still holds. The Runner sets it; a client never does.
	ReviewedAt time.Time `json:"reviewedAt,omitzero"`
	// Confirm: this save says the profile is still accurate. Never stored.
	Confirm bool `json:"-"`
	// Lines dates each line of the free text. The Runner keeps it.
	Lines []Line `json:"lines,omitempty"`
}

// Line is one line of a profile's free text and when the person wrote it.
type Line struct {
	Field string    `json:"field"`
	Text  string    `json:"text"`
	Since time.Time `json:"since"`
}

// texts are the free-text fields, in the order the profile shows them.
func (a About) texts() []struct{ field, text string } {
	return []struct{ field, text string }{{"background", a.Background}, {"strengths", a.Strengths}, {"growing", a.Growing}, {"communication", a.Communication}}
}

// Expertise is how well the person knows one area.
type Expertise struct {
	Area  string `json:"area"`
	Level string `json:"level"`
	// Since is when the person gave the area this level. The Runner sets it.
	Since time.Time `json:"since,omitzero"`
}

// StaleAfter is how long a profile holds without the person looking at it
// again: skills change, and a profile nobody reviews misleads (ABOUT_YOU.md).
const StaleAfter = 180 * 24 * time.Hour

// Empty: the profile says nothing.
func (a About) Empty() bool {
	return strings.TrimSpace(a.Background+a.Strengths+a.Growing+a.Communication) == "" && len(a.Expertise) == 0
}

// Stale: the person has not changed or confirmed the profile for StaleAfter.
func (a About) Stale(now time.Time) bool {
	return !a.Empty() && !a.ReviewedAt.IsZero() && now.Sub(a.ReviewedAt) > StaleAfter
}

// sameContent compares the values that a person edits, excluding timestamps.
func (a About) sameContent(b About) bool {
	return a.Background == b.Background && a.Strengths == b.Strengths &&
		a.Growing == b.Growing && a.Communication == b.Communication &&
		slices.EqualFunc(a.Expertise, b.Expertise, func(x, y Expertise) bool {
			return x.Area == y.Area && x.Level == y.Level
		})
}

// stamped is next as the Runner saves it over prev: an area keeps its date
// while its level does, and the profile is reviewed now when it changed or
// the person confirmed it. A client's own dates are never kept.
func stamped(prev, next About, now time.Time) About {
	since := map[string]time.Time{}
	for _, e := range prev.Expertise {
		since[strings.ToLower(strings.TrimSpace(e.Area))+"\x00"+e.Level] = e.Since
	}
	out := next
	out.Confirm = false
	out.Expertise = make([]Expertise, 0, len(next.Expertise))
	for _, e := range next.Expertise {
		if e.Since = since[strings.ToLower(strings.TrimSpace(e.Area))+"\x00"+e.Level]; e.Since.IsZero() {
			e.Since = now
		}
		out.Expertise = append(out.Expertise, e)
	}
	if len(out.Expertise) == 0 {
		out.Expertise = nil
	}
	// A line keeps its date while the person keeps its words.
	wrote, dated := map[string]time.Time{}, map[string]bool{}
	for _, l := range prev.Lines {
		wrote[l.Field+"\x00"+l.Text] = l.Since
	}
	out.Lines = nil
	for _, t := range next.texts() {
		for _, line := range strings.Split(t.text, "\n") {
			key := t.field + "\x00" + strings.TrimSpace(line)
			if strings.TrimSpace(line) == "" || dated[key] {
				continue
			}
			dated[key] = true
			since := wrote[key]
			if since.IsZero() {
				since = now
			}
			out.Lines = append(out.Lines, Line{Field: t.field, Text: strings.TrimSpace(line), Since: since})
		}
	}
	switch {
	case out.Empty():
		out.ReviewedAt = time.Time{}
	case next.Confirm, prev.ReviewedAt.IsZero(), !prev.sameContent(next):
		out.ReviewedAt = now
	default:
		out.ReviewedAt = prev.ReviewedAt
	}
	return out
}

// Expertise levels, least to most.
const (
	LevelNew     = "new"
	LevelWorking = "working"
	LevelExpert  = "expert"
)

// AboutLimit bounds the profile's text: it is in every agent's briefing.
const AboutLimit = 8 << 10

// MaxExpertise bounds the areas a profile lists.
const MaxExpertise = 32

func validateAbout(a About) error {
	size := len(a.Background) + len(a.Strengths) + len(a.Growing) + len(a.Communication)
	if len(a.Expertise) > MaxExpertise {
		return fmt.Errorf("list at most %d areas of expertise", MaxExpertise)
	}
	seen := map[string]bool{}
	for _, e := range a.Expertise {
		area := strings.TrimSpace(e.Area)
		if area == "" || len(area) > 80 || strings.ContainsAny(area, "\r\n") {
			return errors.New("name each area of expertise on one line, up to 80 characters")
		}
		if e.Level != LevelNew && e.Level != LevelWorking && e.Level != LevelExpert {
			return errors.New("an area's level is new, working or expert")
		}
		if key := strings.ToLower(area); seen[key] {
			return fmt.Errorf("%q is listed twice", area)
		} else {
			seen[key] = true
		}
		size += len(area)
	}
	if size > AboutLimit {
		return errors.New("keep what agents know about you under 8 KiB: it is in every briefing")
	}
	return nil
}

// Review is how agent reviews start: the default reviewer ("" the other
// provider than the reviewed conversation's, else a profile id), the brief
// template ("" the built-in one) and whether a turn that changed files starts
// one on its own.
type Review struct {
	Reviewer  string `json:"reviewer,omitempty"`
	Template  string `json:"template,omitempty"`
	AutoStart bool   `json:"autoStart,omitempty"`
	// Loop is how findings reach the author between rounds: "ask" (the
	// person sends them; "" too), "auto" or "off". MaxRounds: 0 is 3.
	Loop      string `json:"loop,omitempty"`
	MaxRounds int    `json:"maxRounds,omitempty"`
	// ReviewerMode is who reviews by default: "other" (the other agent than
	// the author's), "same" (the author's agent, a fresh conversation) or
	// "fixed" (Reviewer, a profile id or a provider, on ReviewerModel). ""
	// is "fixed" when Reviewer is set, else "other" (ReviewerModeOf).
	ReviewerMode  string `json:"reviewerMode,omitempty"`
	ReviewerModel string `json:"reviewerModel,omitempty"`
}

// Reviewer modes.
const (
	ReviewerOther = "other"
	ReviewerSame  = "same"
	ReviewerFixed = "fixed"
)

// ReviewerModeOf is the mode a review setting means, an older one without a
// mode included: a reviewer named is a fixed one.
func (r Review) ReviewerModeOf() string {
	if r.ReviewerMode != "" {
		return r.ReviewerMode
	}
	if r.Reviewer != "" {
		return ReviewerFixed
	}
	return ReviewerOther
}

type memorySetting struct {
	mode  string
	reset uint64
}

// StructuredMemory runs under the engine lock. Read the published setting
// without waiting on a preferences file sync or cloning the entire profile.
// reset invalidates slots even when Off and re-enable happen between turns.
func (s *Store) StructuredMemory() (mode string, reset uint64) {
	v := s.memory.Load()
	return v.mode, v.reset
}

type Store struct {
	memory atomic.Pointer[memorySetting]
	mu     sync.RWMutex
	path   string
	data   Data
	// base are the rates the person's own override, asked for at every read:
	// the model catalog can change while the Runner runs.
	base func() telemetry.RateCard
	// Now is the clock that dates the person's profile; a test sets it.
	Now func() time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC().Truncate(time.Second)
	}
	return time.Now().UTC().Truncate(time.Second)
}

var ErrConflict = errors.New("settings changed in another window; reload before saving")

func installationChannel() string {
	switch channel := os.Getenv("LAZYBOX_V2_CHANNEL"); channel {
	case "dev", "working":
		return channel
	default:
		return "standalone"
	}
}

func Open(path string, base func() telemetry.RateCard) (*Store, error) {
	s := &Store{path: path, base: base, data: Data{Revision: 1, Naming: "repositories", Context: DefaultContext, Prices: telemetry.RateCard{}}}
	raw, err := os.ReadFile(path)
	if err == nil {
		if len(raw) > 1<<20 {
			return nil, errors.New("settings too large")
		}
		if err = json.Unmarshal(raw, &s.data); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	channel := installationChannel()
	s.data.Developer.DefaultEnabled = channel == "dev"
	// A build change can turn Developer Mode on. Keep the destination,
	// but never carry feedback consent to another installation.
	if s.data.Developer.Workspace == "" || s.data.Developer.FeedbackChannel != channel {
		s.data.Developer.FeedbackChannel = ""
		delete(s.data.Developer.Choices, Feedback)
	}
	if err = validate(s.data); err != nil {
		return nil, err
	}
	s.memory.Store(&memorySetting{mode: s.data.effectiveMemory(), reset: s.data.MemoryEpoch})
	return s, nil
}
func validate(d Data) error {
	if err := d.Developer.validate(); err != nil {
		return err
	}
	switch d.StructuredMemory {
	case "", "off", "shadow", "recall", "sessions", "auto":
	default:
		return errors.New("structured memory must be off, shadow, recall, sessions or auto")
	}
	if d.Revision == 0 || (d.Naming != "repositories" && d.Naming != "generated") {
		return errors.New("invalid settings version or naming mode")
	}
	if d.Permission != "" && d.Permission != "ask" && d.Permission != "read-only" && d.Permission != "yolo" {
		return errors.New("invalid default permissions")
	}
	if d.ProcessBackend != "" && d.ProcessBackend != "sessionhost" && d.ProcessBackend != "tmux" {
		return errors.New("invalid process backend")
	}
	if len(d.Context)+len(d.ClaudeContext)+len(d.CodexContext) > 64<<10 {
		return errors.New("agent context exceeds 64 KiB")
	}
	if err := validateAbout(d.About); err != nil {
		return err
	}
	if err := validateSkillSources(d.SkillSources); err != nil {
		return err
	}
	if len(d.Review.Reviewer) > 128 || strings.ContainsAny(d.Review.Reviewer, " \t\r\n") {
		return errors.New("invalid default reviewer")
	}
	if m := d.Review.ReviewerMode; m != "" && m != ReviewerOther && m != ReviewerSame && m != ReviewerFixed {
		return errors.New("the default reviewer is other, same or fixed")
	}
	if d.Review.ReviewerMode == ReviewerFixed && d.Review.Reviewer == "" {
		return errors.New("choose the agent that reviews")
	}
	if len(d.Review.ReviewerModel) > 128 || strings.ContainsAny(d.Review.ReviewerModel, " \t\r\n") {
		return errors.New("invalid reviewer model")
	}
	if d.Review.Loop != "" && d.Review.Loop != "ask" && d.Review.Loop != "auto" && d.Review.Loop != "off" {
		return errors.New("the review loop is ask, auto or off")
	}
	if d.Review.MaxRounds < 0 || d.Review.MaxRounds > 10 {
		return errors.New("a review loop runs 1 to 10 rounds")
	}
	if len(d.Review.Template) > 32<<10 {
		return errors.New("the review brief template is limited to 32 KiB")
	}
	if len(d.Notices) > 16 {
		return errors.New("at most 16 notices")
	}
	for _, id := range d.Notices {
		if id == "" || len(id) > 64 {
			return errors.New("invalid notice")
		}
	}
	if len(d.RotationExcluded) > 256 {
		return errors.New("at most 256 subscriptions excluded from switching")
	}
	for _, id := range d.RotationExcluded {
		if id == "" || len(id) > 128 {
			return errors.New("invalid subscription excluded from switching")
		}
	}
	if len(d.Prices) > 512 {
		return errors.New("at most 512 model price overrides")
	}
	for key, rate := range d.Prices {
		if err := validateRate(key, rate); err != nil {
			return err
		}
	}
	return nil
}
func validateRate(key string, r telemetry.Rate) error {
	provider, model, ok := strings.Cut(key, "/")
	if !ok || (provider != "claude" && provider != "codex") || model == "" || len(model) > 128 || strings.ContainsAny(model, " /\n\r\t") {
		return errors.New("provider and exact model ID required")
	}
	if r.Input <= 0 || r.Output <= 0 || r.Version == "" || len(r.Version) > 128 {
		return errors.New("positive input/output prices and a price version required")
	}
	for _, v := range []int64{r.Input, r.Output, r.CacheRead, r.CacheWrite5m, r.CacheWrite1h, r.MaxInput} {
		if v < 0 || v > 1e9 {
			return errors.New("invalid price or input threshold")
		}
	}
	return nil
}
func clone(d Data) Data {
	d.Developer.Choices = maps.Clone(d.Developer.Choices)
	copy := telemetry.RateCard{}
	for k, v := range d.Prices {
		copy[k] = v
	}
	d.Prices = copy
	d.RotationExcluded = append([]string(nil), d.RotationExcluded...)
	d.Notices = append([]string(nil), d.Notices...)
	d.About.Expertise = append([]Expertise(nil), d.About.Expertise...)
	d.About.Lines = append([]Line(nil), d.About.Lines...)
	sources := make([]SkillSource, 0, len(d.SkillSources))
	for _, source := range d.SkillSources {
		sources = append(sources, SkillSource{Path: source.Path, Skills: append([]string(nil), source.Skills...)})
	}
	if d.SkillSources = sources; len(sources) == 0 {
		d.SkillSources = nil
	}
	return d
}
func (s *Store) Snapshot() Data { s.mu.RLock(); defer s.mu.RUnlock(); return clone(s.data) }
func (s *Store) SnapshotRates() (Data, telemetry.RateCard) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rates := telemetry.RateCard{}
	if s.base != nil {
		for k, v := range s.base() {
			rates[k] = v
		}
	}
	for k, v := range s.data.Prices {
		rates[k] = v
	}
	return clone(s.data), rates
}
func (s *Store) Rates() telemetry.RateCard                 { _, rates := s.SnapshotRates(); return rates }
func (s *Store) Price(r telemetry.Record) telemetry.Record { return s.Rates().Price(r) }
func (s *Store) commit(next Data) error {
	next.Developer.DefaultEnabled = s.data.Developer.DefaultEnabled
	next.Developer.Choices = maps.Clone(next.Developer.Choices)
	next.Developer.FeedbackChannel = ""
	if next.Developer.Choices[Feedback] {
		next.Developer.FeedbackChannel = installationChannel()
	}
	if err := validate(next); err != nil {
		return err
	}
	next.MemoryEpoch = s.data.MemoryEpoch
	if next.effectiveMemory() != s.data.effectiveMemory() {
		// Only preview and recall share an index. Switching to or from either
		// session mode must forget parked references, even between turns.
		excerpts := func(mode string) bool { return mode == "shadow" || mode == "recall" }
		if !excerpts(s.data.effectiveMemory()) || !excerpts(next.effectiveMemory()) {
			next.MemoryEpoch++
		}
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".settings-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(f.Name(), s.path)
	}
	if err != nil {
		return err
	}
	if next.effectiveMemory() != s.data.effectiveMemory() {
		s.memory.Store(&memorySetting{mode: next.effectiveMemory(), reset: next.MemoryEpoch})
	}
	s.data = next
	return nil
}
func (s *Store) Save(next Data) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next.Revision != s.data.Revision {
		return ErrConflict
	}
	next.Prices = clone(s.data).Prices
	next.About = stamped(s.data.About, next.About, s.now())
	next.Revision++
	return s.commit(next)
}

// SetAbout saves the person's profile alone, whatever the revision: the
// interview that learns it (ABOUT_YOU.md) is not a Settings window. A
// Settings window open meanwhile is refused its next save and reloads.
func (s *Store) SetAbout(about About) error {
	return s.SetAboutIfCurrent(about, nil)
}

// SetAboutIfCurrent checks the optional snapshot and saves under one lock.
// An unrelated settings edit can coexist with an interview's profile edit.
func (s *Store) SetAboutIfCurrent(about About, expected *About) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if expected != nil && !s.data.About.sameContent(*expected) {
		if s.data.About.sameContent(about) {
			return nil // The other writer already applied this edit.
		}
		return ErrConflict
	}
	next := clone(s.data)
	next.About = stamped(s.data.About, about, s.now())
	// Unchanged: no revision, so no Settings window is asked to reload.
	if comparable(next) == comparable(s.data) {
		return nil
	}
	next.Revision++
	return s.commit(next)
}

// Migrate records that one-time migration n ran, after apply changed what it
// carries over and added notices for the person. It changes the revision only
// when something a client sees changed, so a fresh Runner's settings stay at
// their first revision.
func (s *Store) Migrate(n int, apply func(*Data)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Migration >= n {
		return nil
	}
	next := clone(s.data)
	if apply != nil {
		apply(&next)
	}
	next.Migration, next.Revision = n, s.data.Revision
	seen := clone(s.data)
	seen.Migration = n
	if a, b := comparable(next), comparable(seen); a != b {
		next.Revision++
	}
	return s.commit(next)
}

// comparable is d as a client would compare it.
func comparable(d Data) string { data, _ := json.Marshal(d); return string(data) }

func (s *Store) SetRate(revision uint64, key string, rate telemetry.Rate, remove bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if revision != s.data.Revision {
		return ErrConflict
	}
	next := clone(s.data)
	next.Revision++
	if remove {
		delete(next.Prices, key)
	} else {
		rate.Version = fmt.Sprintf("custom-%s-r%d", time.Now().UTC().Format("2006-01-02"), next.Revision)
		if err := validateRate(key, rate); err != nil {
			return err
		}
		next.Prices[key] = rate
	}
	return s.commit(next)
}
