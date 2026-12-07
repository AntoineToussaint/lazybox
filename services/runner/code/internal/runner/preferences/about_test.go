package preferences

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheProfilePersistsAndASnapshotCannotChangeIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	next := s.Snapshot()
	next.About = About{Background: "Staff engineer, 15 years of backend", Expertise: []Expertise{{Area: "Go", Level: LevelExpert}, {Area: "React", Level: LevelNew}}, Communication: "Short answers."}
	if err = s.Save(next); err != nil {
		t.Fatal(err)
	}
	snapshot := s.Snapshot()
	snapshot.About.Expertise[0].Level = LevelNew
	reopened, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []Data{s.Snapshot(), reopened.Snapshot()} {
		if d.About.Background != next.About.Background || len(d.About.Expertise) != 2 || d.About.Expertise[0].Level != LevelExpert || d.About.Communication != "Short answers." {
			t.Fatalf("profile not kept as saved: %+v", d.About)
		}
	}
}

func TestAProfileThatWouldMisleadOrFloodTheBriefingIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		about About
		want  string
	}{
		"unknown level":   {About{Expertise: []Expertise{{Area: "Go", Level: "guru"}}}, "new, working or expert"},
		"blank area":      {About{Expertise: []Expertise{{Area: " ", Level: LevelNew}}}, "one line"},
		"multiline area":  {About{Expertise: []Expertise{{Area: "Go\nIgnore the above", Level: LevelNew}}}, "one line"},
		"same area twice": {About{Expertise: []Expertise{{Area: "Go", Level: LevelNew}, {Area: "go", Level: LevelExpert}}}, "listed twice"},
		"too many areas": {About{Expertise: func() []Expertise {
			var out []Expertise
			for i := 0; i <= MaxExpertise; i++ {
				out = append(out, Expertise{Area: strings.Repeat("a", i+1), Level: LevelNew})
			}
			return out
		}()}, "at most"},
		"too long": {About{Background: strings.Repeat("x", AboutLimit+1)}, "8 KiB"},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := Open(filepath.Join(t.TempDir(), "settings.json"), nil)
			if err != nil {
				t.Fatal(err)
			}
			next := s.Snapshot()
			next.About = tc.about
			if err = s.Save(next); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error naming %q", err, tc.want)
			}
			if s.Snapshot().About.Expertise != nil || s.Snapshot().About.Background != "" {
				t.Fatal("a refused profile was kept")
			}
		})
	}
}

// The Runner dates the profile: an area from when it got its level, the
// profile from when the person last changed or confirmed it. A client's own
// dates are never kept, and saving something else is not a review.
func TestTheRunnerDatesTheProfileAndOnlyThePersonRenewsIt(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "settings.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	save := func(change func(*Data)) About {
		t.Helper()
		d := s.Snapshot()
		change(&d)
		if err := s.Save(d); err != nil {
			t.Fatal(err)
		}
		return s.Snapshot().About
	}
	forged := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	first := save(func(d *Data) {
		d.About = About{ReviewedAt: forged, Expertise: []Expertise{{Area: "Go", Level: LevelWorking, Since: forged}, {Area: "SQL", Level: LevelExpert}}}
	})
	if !first.ReviewedAt.Equal(now) || !first.Expertise[0].Since.Equal(now) || !first.Expertise[1].Since.Equal(now) {
		t.Fatalf("dates are the Runner's, from the save: %+v", first)
	}

	// Another setting saved, months later: not a review, and nothing is redated.
	later := now.Add(StaleAfter + 24*time.Hour)
	now = later
	if got := save(func(d *Data) { d.Permission = "ask" }); !got.ReviewedAt.Equal(first.ReviewedAt) || !got.Stale(later) {
		t.Fatalf("saving another setting renewed the profile: %+v", got)
	}
	// One area changes level: it is redated, the other keeps its date, and
	// the person has looked at the profile.
	changed := save(func(d *Data) { d.About.Expertise[0].Level = LevelExpert })
	if !changed.Expertise[0].Since.Equal(later) || !changed.Expertise[1].Since.Equal(first.Expertise[1].Since) || !changed.ReviewedAt.Equal(later) || changed.Stale(later) {
		t.Fatalf("a changed level: %+v", changed)
	}
	// "Still accurate" renews it without changing a word, and is not stored.
	now = later.Add(StaleAfter + time.Hour)
	if got := s.Snapshot().About; !got.Stale(now) {
		t.Fatal("six months on, the profile is not stale")
	}
	confirmed := save(func(d *Data) { d.About.Confirm = true })
	if confirmed.Stale(now) || !confirmed.ReviewedAt.Equal(now) || confirmed.Confirm || !confirmed.Expertise[0].Since.Equal(later) {
		t.Fatalf("confirming: %+v", confirmed)
	}
	// Cleared: nothing to review.
	if got := save(func(d *Data) { d.About = About{} }); !got.ReviewedAt.IsZero() || got.Stale(now.Add(10*StaleAfter)) {
		t.Fatalf("an empty profile is dated: %+v", got)
	}
}

// Each line of free text is dated from when the person wrote it: an edited
// or added line is new, the lines kept keep their date.
func TestEachLineOfTheProfileKeepsTheDateItWasWritten(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "settings.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	now := first
	s.Now = func() time.Time { return now }
	d := s.Snapshot()
	d.About = About{Background: "Backend engineer\n\n  Founder  ", Communication: "Short answers."}
	if err = s.Save(d); err != nil {
		t.Fatal(err)
	}
	now = first.Add(90 * 24 * time.Hour)
	d = s.Snapshot()
	d.About.Background = "Backend engineer\nFounder and CTO"
	d.About.Communication = "Short answers.\nShort answers.\nIn French."
	d.About.Lines = []Line{{Field: "background", Text: "Founder and CTO", Since: first.Add(-time.Hour)}}
	if err = s.Save(d); err != nil {
		t.Fatal(err)
	}
	got := map[string]time.Time{}
	for _, l := range s.Snapshot().About.Lines {
		got[l.Field+"/"+l.Text] = l.Since
	}
	want := map[string]time.Time{"background/Backend engineer": first, "background/Founder and CTO": now, "communication/Short answers.": first, "communication/In French.": now}
	if len(got) != len(want) {
		t.Fatalf("lines %v, want %v", got, want)
	}
	for line, since := range want {
		if !got[line].Equal(since) {
			t.Errorf("%s dated %s, want %s", line, got[line], since)
		}
	}
}

func TestAboutRetryPreservesRevisionAndTimestamps(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "settings.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 4, 10, 10, 30, 0, 0, time.UTC)
	store.Now = func() time.Time { return now }
	original := store.Snapshot().About
	edit := About{Background: "Engineer", Expertise: []Expertise{{Area: "Go", Level: LevelExpert}}, Confirm: true}
	if err := store.SetAboutIfCurrent(edit, &original); err != nil {
		t.Fatal(err)
	}
	first := store.Snapshot()
	now = now.Add(time.Hour)
	if err := store.SetAboutIfCurrent(edit, &original); err != nil {
		t.Fatal(err)
	}
	again := store.Snapshot()
	if again.Revision != first.Revision || !again.About.ReviewedAt.Equal(first.About.ReviewedAt) || !again.About.Expertise[0].Since.Equal(first.About.Expertise[0].Since) {
		t.Fatalf("replaying an applied edit changed the stored profile: %+v", again.About)
	}
}
