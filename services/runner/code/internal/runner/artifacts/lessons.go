package artifacts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

// LessonsSchema is the typed report a lesson review publishes (Lessons,
// formerly Compound Engineering: EXTENSIONS.md): what the review found and
// each proposed lesson on its own, so the Learning inbox can list, accept,
// reject and apply them one by one. The silent archive review writes it from
// the assistant's reply; the interactive review's agent publishes it with
// `lazybox artifact put FILE --id archive-…` (start from `lazybox artifact
// template lessons`), and the store refuses a version that does not validate,
// naming the reason. Older prose reports stay Markdown and read as legacy.
const LessonsSchema = "lessons.v1"

// What a lesson review came to.
const (
	// LessonsProposed: one proposal or more.
	LessonsProposed = "proposals"
	// LessonsNone: the review ran and found no new lesson. Recorded, so
	// "reviewed, nothing new" is never the same as "never ran".
	LessonsNone = "no-lessons"
	// LessonsInProgress: an interactive review is under way.
	LessonsInProgress = "in-progress"
)

// The scopes a lesson has: the repository's instructions, or the person.
const (
	ScopeRepository = "repository"
	ScopePersonal   = "personal"
)

// The parts of the person's profile a personal lesson can join.
var PersonalSections = []string{"style", "verification", "ask"}

// Limits on one lessons document.
const (
	maxLessonProposals = 50
	maxLessonText      = 16 << 10
	maxLessonQuote     = 2000
	maxLessonEvidence  = 8
)

// Lessons is a lessons.v1 document.
type Lessons struct {
	Schema    string           `json:"schema"`
	Outcome   string           `json:"outcome"`
	Summary   string           `json:"summary,omitempty"`
	Proposals []LessonProposal `json:"proposals"`
}

// LessonProposal is one proposed lesson.
type LessonProposal struct {
	// ID is unique in its document: [A-Za-z0-9_-], up to 64.
	ID    string `json:"id"`
	Title string `json:"title"`
	// Scope is repository (an instruction file's edit) or personal (about
	// the person: their profile, never a repository).
	Scope string `json:"scope"`
	// Target is the instruction file a repository lesson edits.
	Target *LessonTarget `json:"target,omitempty"`
	// Section is where a personal lesson joins the person's profile: style,
	// verification or ask.
	Section string     `json:"section,omitempty"`
	Edit    LessonEdit `json:"edit"`
	// Rationale says why it is a lasting lesson, and how to verify it.
	Rationale string           `json:"rationale,omitempty"`
	Evidence  []LessonEvidence `json:"evidence"`
}

// LessonTarget is the file a repository lesson edits: a workspace path,
// "<repository folder>/<path in the repository>", ending in .md, usually the
// nearest AGENTS.md. New is a file the edit creates.
type LessonTarget struct {
	Path string `json:"path"`
	New  bool   `json:"new,omitempty"`
}

// LessonEdit is the exact edit: Find, when given, is text the file holds
// exactly once and Text replaces it; without Find, Text is added at the end
// of the file (or is the whole new file). A personal lesson has Text only.
type LessonEdit struct {
	Find string `json:"find,omitempty"`
	Text string `json:"text"`
}

// LessonEvidence is what justifies a lesson: a quote from the work, and the
// conversation and the turn (the journal sequence its excerpt names) it is from.
type LessonEvidence struct {
	Quote        string `json:"quote"`
	Conversation string `json:"conversation"`
	Turn         uint64 `json:"turn,omitempty"`
}

var lessonID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ParseLessons reads and validates a lessons.v1 document: a refusal wraps
// ErrInvalid and names the proposal and the reason.
func ParseLessons(content string) (Lessons, error) {
	var doc Lessons
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		return Lessons{}, fmt.Errorf("%w: a lessons.v1 document is a JSON object (lazybox artifact template lessons): %v", ErrInvalid, err)
	}
	if decoder.More() {
		return Lessons{}, fmt.Errorf("%w: one lessons.v1 object only", ErrInvalid)
	}
	return doc, doc.Validate()
}

// Validate checks every rule of lessons.v1.
func (doc Lessons) Validate() error {
	invalid := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
	}
	if doc.Schema != LessonsSchema {
		return invalid("expected schema %s", LessonsSchema)
	}
	if !utf8.ValidString(doc.Summary) || len(doc.Summary) > maxLessonText {
		return invalid("summary is UTF-8 text of at most 16 KiB")
	}
	switch doc.Outcome {
	case LessonsProposed:
		if len(doc.Proposals) == 0 {
			return invalid("outcome proposals needs at least one proposal; with none, the outcome is no-lessons")
		}
	case LessonsNone, LessonsInProgress:
		if len(doc.Proposals) != 0 {
			return invalid("outcome %s has no proposals", doc.Outcome)
		}
	default:
		return invalid("outcome is proposals, no-lessons or in-progress, not %q", doc.Outcome)
	}
	if doc.Proposals == nil {
		return invalid("proposals is a list (empty when there are none)")
	}
	if len(doc.Proposals) > maxLessonProposals {
		return invalid("at most %d proposals", maxLessonProposals)
	}
	seen := map[string]bool{}
	for i, p := range doc.Proposals {
		name := fmt.Sprintf("proposal %d", i+1)
		if !lessonID.MatchString(p.ID) {
			return invalid("%s needs an id of letters, digits, - or _ (up to 64)", name)
		}
		name = "proposal " + p.ID
		if seen[p.ID] {
			return invalid("%s appears twice", name)
		}
		seen[p.ID] = true
		if err := p.validate(); err != nil {
			return invalid("%s: %v", name, err)
		}
	}
	return nil
}

func (p LessonProposal) validate() error {
	if strings.TrimSpace(p.Title) == "" || utf8.RuneCountInString(p.Title) > MaxTitle || strings.ContainsAny(p.Title, "\n\r") {
		return fmt.Errorf("a title of one line, up to %d characters, is required", MaxTitle)
	}
	if strings.TrimSpace(p.Edit.Text) == "" {
		return errors.New("edit.text, the exact text to add, is required")
	}
	for _, text := range []string{p.Edit.Text, p.Edit.Find, p.Rationale} {
		if len(text) > maxLessonText || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return errors.New("edit and rationale are UTF-8 text of at most 16 KiB each")
		}
	}
	switch p.Scope {
	case ScopeRepository:
		if p.Section != "" {
			return errors.New("a repository lesson has a target, not a section")
		}
		if p.Target == nil {
			return errors.New("a repository lesson names its target file")
		}
		if err := validTargetPath(p.Target.Path); err != nil {
			return err
		}
		if p.Target.New && p.Edit.Find != "" {
			return errors.New("a new file has no text to find")
		}
	case ScopePersonal:
		if p.Target != nil || p.Edit.Find != "" {
			return errors.New("a personal lesson joins the person's profile: no target file and nothing to find")
		}
		if !contains(PersonalSections, p.Section) {
			return fmt.Errorf("a personal lesson's section is style, verification or ask, not %q", p.Section)
		}
	default:
		return fmt.Errorf("scope is repository or personal, not %q", p.Scope)
	}
	if len(p.Evidence) == 0 || len(p.Evidence) > maxLessonEvidence {
		return fmt.Errorf("cite 1 to %d pieces of evidence: a quote and its conversation", maxLessonEvidence)
	}
	for _, e := range p.Evidence {
		if strings.TrimSpace(e.Quote) == "" || len(e.Quote) > maxLessonQuote || !utf8.ValidString(e.Quote) {
			return fmt.Errorf("each piece of evidence quotes the work (up to %d bytes)", maxLessonQuote)
		}
		if !segment.MatchString(e.Conversation) {
			return errors.New("each piece of evidence names its conversation (the id after “Conversation” in the evidence)")
		}
	}
	return nil
}

// validTargetPath accepts a workspace path to a Markdown file inside a
// repository folder: "<folder>/<path>.md", relative, without . or .. parts.
func validTargetPath(target string) error {
	clean := path.Clean(target)
	if target == "" || clean != target || path.IsAbs(target) || strings.HasPrefix(clean, "../") || clean == ".." || strings.ContainsAny(target, "\\\x00") {
		return fmt.Errorf("target.path %q is not a clean workspace path such as api/AGENTS.md", target)
	}
	folder, rest, found := strings.Cut(clean, "/")
	if !found || folder == "" || rest == "" || strings.HasPrefix(folder, ".") {
		return fmt.Errorf("target.path %q starts with the repository's folder, such as api/AGENTS.md", target)
	}
	for _, part := range strings.Split(rest, "/") {
		if part == ".git" {
			return fmt.Errorf("target.path %q is inside .git", target)
		}
	}
	if !strings.EqualFold(path.Ext(clean), ".md") {
		return fmt.Errorf("target.path %q is not a Markdown instruction file (.md)", target)
	}
	return nil
}

func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

// Encode is the document as its artifact stores it.
func (doc Lessons) Encode() (string, error) {
	if doc.Proposals == nil {
		doc.Proposals = []LessonProposal{}
	}
	if err := doc.Validate(); err != nil {
		return "", err
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(doc); err != nil {
		return "", err
	}
	return out.String(), nil
}

// PublishLessons is PublishReview for a lessons.v1 document: a JSON report
// whose every version validates. Each round (Source.TurnID) is published once.
func (s *Store) PublishLessons(ws, id, title string, doc Lessons, source Source) (Document, error) {
	content, err := doc.Encode()
	if err != nil {
		return Document{}, err
	}
	return s.publishReview(ws, id, title, content, "", "json", source)
}
