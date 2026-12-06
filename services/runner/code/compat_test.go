package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/statecompat"
	"github.com/AntoineToussaint/lazybox/services/runner/code/pkg/adapters"
)

func TestRunnerGenerationFenceAtStartup(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CONFIG", "")
	endOfPreflight := errors.New("address lookup reached")
	for _, tc := range []struct {
		name, marker, wantError string
	}{
		{"legacy", "", ""},
		{"current", `{"minRunnerGeneration":0}`, ""},
		{"pilot", `{"minRunnerGeneration":1}`, ""},
		{"future", `{"minRunnerGeneration":2}`, "requires Runner generation 2"},
		{"missing field", `{}`, "minRunnerGeneration"},
		{"null", `{"minRunnerGeneration":null}`, "minRunnerGeneration"},
		{"negative", `{"minRunnerGeneration":-1}`, "compat.json"},
		{"truncated", `{"minRunnerGeneration":`, "compat.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("LAZYBOX_V2_STATE", dir)
			if tc.marker != "" {
				if err := os.WriteFile(filepath.Join(dir, "compat.json"), []byte(tc.marker), 0600); err != nil {
					t.Fatal(err)
				}
			}
			// A second attempt also verifies a refused start released the Runner lock.
			for range 2 {
				_, err := configureRunnerAt(t.Context(), &adapters.Configuration{}, func() (string, error) {
					return "", endOfPreflight
				})
				if tc.wantError == "" {
					if !errors.Is(err, endOfPreflight) {
						t.Fatalf("compatible state: %v", err)
					}
				} else if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("startup error = %v, want %q", err, tc.wantError)
				}
			}
		})
	}
}

func TestDanglingGenerationMarkerIsNotLegacyState(t *testing.T) {
	dir := t.TempDir()
	if err := os.Symlink("missing", filepath.Join(dir, "compat.json")); err != nil {
		t.Fatal(err)
	}
	if err := statecompat.Check(dir); err == nil || !strings.Contains(err.Error(), "compat.json") {
		t.Fatalf("dangling compatibility marker: %v", err)
	}
}
