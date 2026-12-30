package runner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/reviews"
)

// Settings saved while "ask" was the review loop's default hold it as if it
// were a choice. Once, on start, it becomes the current default, with a
// notice; "off" is kept, new state says nothing, and an "ask" chosen
// afterwards is the person's and stays.
func TestASavedAskFromTheOldDefaultBecomesAutomaticOnceWithANotice(t *testing.T) {
	open := func(t *testing.T, state string) *Bench {
		t.Helper()
		b, err := New(Config{State: state})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close() })
		return b
	}
	saved := func(t *testing.T, loop string) string {
		t.Helper()
		state := t.TempDir()
		raw, _ := json.Marshal(map[string]any{"revision": 4, "naming": "repositories", "migration": 1, "review": map[string]any{"loop": loop, "maxRounds": 3}})
		if err := os.WriteFile(filepath.Join(state, "runner-settings.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return state
	}

	state := saved(t, reviews.LoopAsk)
	b := open(t, state)
	d := b.Preferences.Snapshot()
	if mode, _ := reviews.LoopMode(d.Review.Loop); d.Review.Loop != "" || mode != reviews.LoopAuto || !slices.Contains(d.Notices, NoticeReviewLoopAutomatic) || d.Review.MaxRounds != 3 || d.Revision != 5 {
		t.Fatalf("a saved ask did not become the automatic default, with its notice: %+v", d)
	}
	// The person reads the notice and chooses "ask": theirs now, across restarts.
	d.Review.Loop, d.Notices = reviews.LoopAsk, nil
	if err := b.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	_ = b.Close()
	if d = open(t, state).Preferences.Snapshot(); d.Review.Loop != reviews.LoopAsk || len(d.Notices) != 0 {
		t.Fatalf("an ask chosen after the migration was changed again: %+v", d)
	}

	if d = open(t, saved(t, reviews.LoopOff)).Preferences.Snapshot(); d.Review.Loop != reviews.LoopOff || len(d.Notices) != 0 {
		t.Fatalf("one pass was never a default and is kept: %+v", d)
	}
	if d = open(t, t.TempDir()).Preferences.Snapshot(); d.Review.Loop != "" || len(d.Notices) != 0 || d.Revision != 1 {
		t.Fatalf("new state has nothing to migrate and nothing to say: %+v", d)
	}
}

func TestDeveloperModeUpgradeNotice(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "working")
	state := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "runner-settings.json"), []byte(`{"migration":2,"revision":4,"naming":"repositories"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		b, err := New(Config{State: state})
		if err != nil {
			t.Fatal(err)
		}
		d := b.Preferences.Snapshot()
		didNotify := slices.Contains(d.Notices, "developer-mode-paused")
		d.Notices = nil
		err = b.Preferences.Save(d)
		_ = b.Close()
		if err != nil || didNotify != want {
			t.Fatalf("notice %v, want %v, save %v", didNotify, want, err)
		}
	}
}

func TestDeveloperModeNoticeAfterReturningFromDev(t *testing.T) {
	state := t.TempDir()
	for _, channel := range []string{"dev", "working"} {
		t.Setenv("LAZYBOX_V2_CHANNEL", channel)
		b, err := New(Config{State: state})
		if err != nil {
			t.Fatal(err)
		}
		d := b.Preferences.Snapshot()
		_ = b.Close()
		if slices.Contains(d.Notices, "developer-mode-paused") != (channel == "working") {
			t.Fatal(channel, d.Notices)
		}
	}
}
