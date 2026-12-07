package runner

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
)

// legacyCodingLines is the briefing's text of a profile as the Runner wrote
// it before Know Me's items: a label, then the section's text as saved.
func legacyCodingLines(style, testing, askWhen string) []string {
	var lines []string
	for _, field := range []struct{ label, value string }{{"Coding style", style}, {"Verification", testing}, {"Ask me when", askWhen}} {
		if field.value != "" {
			lines = append(lines, field.label+": "+field.value)
		}
	}
	return lines
}

// A profile an older Runner saved as text becomes items: every line kept,
// in order and in its section, and a briefing that says the same.
func TestKnowMeMigratesTextToItemsLosslesslyWithTheSameBriefing(t *testing.T) {
	cases := []struct{ name, style, testing, askWhen string }{
		{"one line each", "Prefer explicit errors.", "Run go test ./... before saying done.", "Always ask before pushing."},
		{"several lines, one section empty", "Prefer explicit errors.\nUse snake_case for variable names.\n  - never panic in a library", "", "Ask before deleting data.\nAsk before adding a dependency."},
		{"nothing", "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			legacy, _ := json.Marshal(map[string]any{"Style": c.style, "Testing": c.testing, "AskWhen": c.askWhen, "Revision": 3})
			if err := os.WriteFile(filepath.Join(dir, "clone-preferences.json"), legacy, 0o600); err != nil {
				t.Fatal(err)
			}
			b := &Bench{Config: Config{State: dir}}
			p, err := b.clonePreferences()
			if err != nil {
				t.Fatal(err)
			}
			// Briefing-equivalent: byte for byte, so a running conversation hears no change.
			if got, want := aboutBriefing(preferences.About{}, p.codingLines(), time.Now()), aboutBriefing(preferences.About{}, legacyCodingLines(c.style, c.testing, c.askWhen), time.Now()); got != want {
				t.Fatalf("the briefing changed with the migration:\n%q\nwant\n%q", got, want)
			}
			// Lossless: each line is one item of its section, in order, as written.
			for _, section := range []struct{ id, text string }{{SectionStyle, c.style}, {SectionTesting, c.testing}, {SectionAskWhen, c.askWhen}} {
				var texts []string
				for _, item := range p.Items {
					if item.Section == section.id {
						texts = append(texts, item.Text)
						if item.Source != SourceWritten || item.ID == "" {
							t.Fatalf("a migrated line is the person's, with an id: %+v", item)
						}
					}
				}
				if want := cloneLines(section.text); !slices.Equal(texts, want) {
					t.Fatalf("%s: items %q, want %q", section.id, texts, want)
				}
			}
			// Stable until saved: the same ids on every read.
			again, _ := b.clonePreferences()
			if !slices.Equal(again.Items, p.Items) || p.Revision != 3 {
				t.Fatalf("a second read made other items: %+v / %+v", again.Items, p.Items)
			}
		})
	}
	// A blank line said nothing: it goes, and every other line stays.
	p := CloneProfile{Style: "First.\n\n   \nSecond.\r\n"}
	p.migrate()
	if len(p.Items) != 2 || p.Items[0].Text != "First." || p.Items[1].Text != "Second." || p.Style != "First.\nSecond." {
		t.Fatalf("blank lines: %+v", p.Items)
	}
}

// What an older client saves as text keeps each line's item and where it
// came from; a line it adds is the person's.
func TestAnOlderClientsTextSaveKeepsWhereEachLineCameFrom(t *testing.T) {
	learned := ClonePreference{ID: "p-1", Section: SectionTesting, Text: "Use table-driven tests.", Source: SourceLearned, Session: "s1", Title: "Parser", AddedAt: 42}
	items := itemsFromText(SectionTesting, "Use table-driven tests.\nRun the narrow test.", []ClonePreference{learned})
	if len(items) != 2 || items[0] != learned || items[1].Source != SourceWritten || items[1].Text != "Run the narrow test." {
		t.Fatalf("items: %+v", items)
	}
	checked, err := checkedItems(items, []ClonePreference{learned}, time.UnixMilli(99))
	if err != nil || checked[0].AddedAt != 42 || checked[1].AddedAt != 99 {
		t.Fatalf("when an item was added is the Runner's: %+v %v", checked, err)
	}
	if _, err := checkedItems([]ClonePreference{{Section: "taste", Text: "x"}}, nil, time.Now()); err == nil {
		t.Fatal("an unknown section was saved")
	}
	if _, err := checkedItems([]ClonePreference{{Section: SectionStyle, Text: "two\nlines"}}, nil, time.Now()); err == nil {
		t.Fatal("an item of two lines was saved")
	}
}

// The answer log is the Runner's state: it outlives the Runner, and keeps
// the newest entries only.
func TestKnowMeAnswerLogIsDurableAndBounded(t *testing.T) {
	dir := t.TempDir()
	b := &Bench{Config: Config{State: dir}}
	for i := range maxCloneActivity + 5 {
		b.recordCloneActivity(nil, CloneActivity{ID: fmt.Sprint("clone-", i), Question: "Naming?", Answer: "snake_case", Reason: strings.Repeat("why ", 400)})
	}
	b.recordCloneActivity(nil, CloneActivity{ID: "ask-1", Question: "Deploy?", Declined: true, Reason: "it is about deployment"})
	restarted := &Bench{Config: Config{State: dir}}
	log, err := restarted.CloneActivity()
	if err != nil {
		t.Fatal(err)
	}
	if len(log) != maxCloneActivity || log[0].ID != "ask-1" || !log[0].Declined || log[len(log)-1].ID != "clone-6" {
		t.Fatalf("want the newest %d, newest first: %d entries, %s … %s", maxCloneActivity, len(log), log[0].ID, log[len(log)-1].ID)
	}
	if len(log[1].Reason) > 520 || log[1].At == 0 {
		t.Fatalf("an entry is bounded and dated: %d bytes, at %d", len(log[1].Reason), log[1].At)
	}
}

func TestDeclineReasonReadsTheModelsAsk(t *testing.T) {
	for reply, want := range map[string]string{"ASK": "It was not sure your preference applies here.", "ASK: it is about deployment": "it is about deployment", "ASK - conflicting preferences": "conflicting preferences"} {
		if got, ok := declineReason(reply); !ok || got != want {
			t.Errorf("%q: %q, want %q", reply, got, want)
		}
	}
	for _, reply := range []string{"snake_case", "ASKED", ""} {
		if _, ok := declineReason(reply); ok {
			t.Errorf("%q read as a decline", reply)
		}
	}
}
