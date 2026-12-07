package runner

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/preferences"
)

func TestAnEmptyProfileAddsNothingToTheBriefing(t *testing.T) {
	if got := aboutBriefing(preferences.About{Background: "  ", Strengths: "\n"}, nil, time.Now()); got != "" {
		t.Fatalf("blank profile briefed: %q", got)
	}
}

func TestTheProfileTellsTheAgentHowToCalibrateAndThatItIsNoReasonToAgree(t *testing.T) {
	got := aboutBriefing(preferences.About{
		Background:    "Founder; backend engineer for 15 years",
		Expertise:     []preferences.Expertise{{Area: "Go", Level: preferences.LevelExpert}, {Area: "React", Level: preferences.LevelWorking}, {Area: "Kubernetes", Level: preferences.LevelNew}},
		Growing:       "Frontend testing",
		Communication: "Terse. I write in capitals for emphasis, not anger.",
	}, nil, time.Now())
	for _, want := range []string{
		"## About the person you work with",
		"not an instruction to agree with them",
		"never lowers the standard of your work",
		"never grants a permission",
		"Background: Founder; backend engineer for 15 years",
		"- Go: expert: skip the basics",
		"- React: working knowledge",
		"- Kubernetes: new to it: explain the concepts",
		"Growing in, where explaining your reasoning helps them learn: Frontend testing",
		"How they want you to communicate: Terse. I write in capitals for emphasis, not anger.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("briefing lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Strengths") {
		t.Errorf("an empty field is briefed:\n%s", got)
	}
}

// A new agent is told the profile; a running one hears an edit once, with
// its next message, and a cleared profile is withdrawn once.
func TestTheProfileReachesNewAndRunningAgents(t *testing.T) {
	b, err := New(Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	fake := &agenttest.Adapter{}
	b.Adapters["codex"] = fake
	d := b.Preferences.Snapshot()
	d.About = preferences.About{Expertise: []preferences.Expertise{{Area: "Rust", Level: preferences.LevelNew}}}
	if err = b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	e, err := b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(e.Saved.Context, "- Rust: new to it") {
		t.Fatalf("a new agent is not told the profile: %q", e.Saved.Context)
	}
	if u := b.BriefingUpdate(e); u.Text != "" {
		t.Fatalf("a new agent already has the current profile: %q", u.Text)
	}

	d = b.Preferences.Snapshot()
	d.About.Expertise[0].Level = preferences.LevelWorking
	if err = b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	u := b.BriefingUpdate(e)
	if !slices.Equal(u.Sections, []string{"about-you"}) || u.Features || !strings.Contains(u.Text, "- Rust: working knowledge") || !strings.Contains(u.Text, "## About the person you work with") {
		t.Fatalf("a running agent does not hear the edit: %+v", u)
	}
	if got := send(t, b, e, fake, "message-1"); got.Context != u.Text {
		t.Fatalf("edit not sent with the next message: %+v", got)
	}
	if b.BriefingUpdate(e).Text != "" {
		t.Fatal("an edit is told once")
	}

	d = b.Preferences.Snapshot()
	d.About = preferences.About{}
	if err = b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	finishTurn(t, e, fake)
	if got := send(t, b, e, fake, "message-2"); !strings.Contains(got.Context, "cleared what they told you about themselves") {
		t.Fatalf("clearing not told: %q", got.Context)
	}
	if b.BriefingUpdate(e).Text != "" {
		t.Fatal("clearing is told once")
	}
}

// The coding preferences the person confirmed are part of who they are: one
// section, under the same frame, and on their own when there is no profile.
func TestConfirmedCodingPreferencesAreBriefedWithTheProfile(t *testing.T) {
	coding := []string{"Coding style: small functions", "Ask me when: a dependency is added"}
	got := aboutBriefing(preferences.About{Background: "Backend engineer"}, coding, time.Now())
	profile, prefs := strings.Index(got, "Background: Backend engineer"), strings.Index(got, codingPreamble)
	if profile < 0 || prefs < profile || !strings.HasSuffix(got, "Coding style: small functions\nAsk me when: a dependency is added") || strings.Count(got, "## ") != 1 {
		t.Fatalf("one section, the profile then the coding preferences:\n%s", got)
	}
	alone := aboutBriefing(preferences.About{}, coding, time.Now())
	if !strings.HasPrefix(alone, aboutPreamble) || !strings.Contains(alone, "Coding style: small functions") {
		t.Fatalf("coding preferences without a profile are not briefed:\n%s", alone)
	}
}

// A profile nobody looked at for six months is briefed as possibly out of
// date; one the person confirmed is not.
func TestAnAgentIsToldWhenTheProfileIsOld(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	about := preferences.About{Expertise: []preferences.Expertise{{Area: "Go", Level: preferences.LevelExpert}}, ReviewedAt: now.Add(-preferences.StaleAfter - time.Hour)}
	if got := aboutBriefing(about, nil, now); !strings.Contains(got, staleNote) {
		t.Fatalf("an old profile is briefed as current:\n%s", got)
	}
	about.ReviewedAt = now.Add(-preferences.StaleAfter + time.Hour)
	if got := aboutBriefing(about, nil, now); strings.Contains(got, "out of date") {
		t.Fatalf("a recent profile is briefed as old:\n%s", got)
	}
}
