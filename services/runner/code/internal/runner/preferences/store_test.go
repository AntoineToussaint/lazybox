package preferences

import (
	"errors"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/telemetry"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsPersistWithoutMutatingBaseAndRejectLostUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "settings.json")
	base := telemetry.DefaultRates()
	s, err := Open(path, func() telemetry.RateCard { return base })
	if err != nil {
		t.Fatal(err)
	}
	original := s.Snapshot()
	if original.Permission != "" || original.Context != DefaultContext || original.Naming != "repositories" {
		t.Fatal(original)
	}
	next := original
	next.Permission = "yolo"
	next.Naming = "generated"
	next.ClaudeContext = "Claude instructions"
	next.RotationExcluded = []string{"spare"}
	if err = s.Save(next); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.Save(original), ErrConflict) {
		t.Fatal("stale settings overwrote newer preferences")
	}
	rate := telemetry.Rate{Input: 1000, Output: 2000, CacheRead: 100}
	if err = s.SetRate(s.Snapshot().Revision, "codex/custom-model", rate, false); err != nil {
		t.Fatal(err)
	}
	d, rates := s.SnapshotRates()
	if !strings.HasPrefix(rates["codex/custom-model"].Version, "custom-") {
		t.Fatal(rates)
	}
	d.Prices["codex/custom-model"] = telemetry.Rate{}
	delete(rates, "codex/gpt-5.4")
	if s.Rates()["codex/custom-model"].Input != 1000 || s.Rates()["codex/gpt-5.4"].Input == 0 {
		t.Fatal("caller mutated store")
	}
	reopened, err := Open(path, telemetry.DefaultRates)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Snapshot().Permission != "yolo" || len(reopened.Snapshot().RotationExcluded) != 1 || reopened.Rates()["codex/custom-model"].Input != 1000 {
		t.Fatal("restart lost settings")
	}
	stat, err := os.Stat(path)
	if err != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("settings are not private", err)
	}
	if err = s.SetRate(s.Snapshot().Revision, "codex/custom-model", telemetry.Rate{}, true); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Rates()["codex/custom-model"]; ok {
		t.Fatal("override not removed")
	}
}
func TestInvalidSettingsAndFailedWriteDoNotChangeMemory(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "settings.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Data){func(d *Data) { d.Naming = "no" }, func(d *Data) { d.Permission = "bypass" }, func(d *Data) { d.Context = strings.Repeat("x", 65537) }, func(d *Data) { d.RotationExcluded = []string{""} }} {
		d := s.Snapshot()
		change(&d)
		if s.Save(d) == nil {
			t.Fatal("invalid settings accepted")
		}
	}
	for _, key := range []string{"unknown/model", "claude/", "codex/bad/model"} {
		if s.SetRate(1, key, telemetry.Rate{Input: 1, Output: 1}, false) == nil {
			t.Fatal("invalid key accepted", key)
		}
	}
	if s.SetRate(1, "codex/model", telemetry.Rate{Input: -1, Output: 1}, false) == nil {
		t.Fatal("invalid price accepted")
	}
	// A directory at the destination forces the atomic rename to fail.
	if err = os.Mkdir(s.path, 0700); err != nil {
		t.Fatal(err)
	}
	d := s.Snapshot()
	d.Permission = "yolo"
	if s.Save(d) == nil {
		t.Fatal("write unexpectedly succeeded")
	}
	if s.Snapshot().Revision != 1 || s.Snapshot().Permission != "" {
		t.Fatal("failed write changed active defaults")
	}
}
func TestLivePricingUsesNewRate(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "settings.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	one, zero := int64(1), int64(0)
	r := telemetry.Record{Scope: telemetry.Scope{Provider: "codex"}, Model: "custom", Status: "complete", Tokens: telemetry.Tokens{Input: &one, Output: &one, CacheRead: &zero, CacheWrite5m: &zero, CacheWrite1h: &zero}}
	if s.Price(r).Nanos != nil {
		t.Fatal("unknown model priced")
	}
	if err = s.SetRate(1, "codex/custom", telemetry.Rate{Input: 1000, Output: 2000}, false); err != nil {
		t.Fatal(err)
	}
	priced := s.Price(r)
	if priced.Nanos == nil || *priced.Nanos != 3000 {
		t.Fatal(priced)
	}
}

func TestStructuredMemoryResetSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	open := func() *Store {
		s, err := Open(path, nil)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	save := func(mode string) uint64 {
		s := open()
		next := s.Snapshot()
		next.Developer.Mode = "on"
		next.StructuredMemory = mode
		if err := s.Save(next); err != nil {
			t.Fatal(err)
		}
		_, epoch := s.StructuredMemory()
		if m, g := open().StructuredMemory(); m != mode || g != epoch {
			t.Fatalf("restarted with %q epoch %d, want %q epoch %d", m, g, mode, epoch)
		}
		return epoch
	}
	original := save("sessions")
	if save("sessions") != original {
		t.Fatal("unrelated save forgot parked sessions")
	}
	save("off")
	again := save("sessions")
	if again == original || save("auto") == again {
		t.Fatal("mode change left old task references valid")
	}
}

func TestDeveloperModeDefaultsAndPersistence(t *testing.T) {
	for _, channel := range []string{"dev", "working", "release", ""} {
		t.Run(channel, func(t *testing.T) {
			t.Setenv("LAZYBOX_V2_CHANNEL", channel)
			path := filepath.Join(t.TempDir(), "settings.json")
			open := func() *Store {
				s, err := Open(path, telemetry.DefaultRates)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			s := open()
			d := s.Snapshot()
			if d.Developer.Active() != (channel == "dev") || d.Developer.Enabled(Factory) != (channel == "dev") || d.Developer.Enabled(Feedback) {
				t.Fatal(d.Developer)
			}
			d.Developer.Mode = "on"
			d.StructuredMemory = "sessions"
			d.Developer.Choices = map[string]bool{Factory: false}
			if err := s.Save(d); err != nil {
				t.Fatal(err)
			}
			d.Developer.Choices[Factory] = true
			if s.Snapshot().Developer.Enabled(Factory) {
				t.Fatal("mutable choice leaked")
			}
			s = open()
			d = s.Snapshot()
			if mode, _ := s.StructuredMemory(); mode != "sessions" || d.Developer.Enabled(Factory) || !d.Developer.Active() {
				t.Fatal(d.Developer, mode)
			}
			d.Developer.Mode = "off"
			if err := s.Save(d); err != nil {
				t.Fatal(err)
			}
			if mode, _ := s.StructuredMemory(); mode != "" || open().Snapshot().Developer.Active() {
				t.Fatal("mode still active")
			}
			if s.Snapshot().StructuredMemory != "sessions" {
				t.Fatal("lost selection")
			}
		})
	}
}

func TestDeveloperModeSwapWithoutDestination(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"developer":{"mode":"default","choices":{"workspace-feedback":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, telemetry.DefaultRates)
	if err != nil {
		t.Fatal(err)
	}
	d := s.Snapshot()
	if !d.Developer.Active() || d.Developer.Enabled(Feedback) {
		t.Fatal(d.Developer)
	}
	d.Developer.Mode = "off"
	d.Developer.Choices = map[string]bool{Feedback: true}
	if err = s.Save(d); err == nil {
		t.Fatal("saved feedback without a destination")
	}
}

func TestDeveloperFeedbackConsentFollowsChannel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	open := func(channel string) *Store {
		t.Helper()
		t.Setenv("LAZYBOX_V2_CHANNEL", channel)
		s, err := Open(path, telemetry.DefaultRates)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open("working")
	d := s.Snapshot()
	d.Developer.Mode = "on"
	d.Developer.Workspace = "destination"
	d.Developer.Choices = map[string]bool{Feedback: true}
	if err := s.Save(d); err != nil {
		t.Fatal(err)
	}
	s = open("working")
	d = s.Snapshot()
	if !d.Developer.Enabled(Feedback) {
		t.Fatal("lost consent on ordinary restart")
	}
	d.Developer.Mode = "default"
	if err := s.Save(d); err != nil {
		t.Fatal(err)
	}
	s = open("dev")
	d = s.Snapshot()
	if !d.Developer.Active() || d.Developer.Enabled(Feedback) || d.Developer.Workspace != "destination" {
		t.Fatal("channel switch must keep destination but require fresh consent", d.Developer)
	}
}
