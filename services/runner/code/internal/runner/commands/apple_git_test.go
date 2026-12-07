package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeAppleGit replaces `xcrun --find git` for one test and forgets any
// answer kept before it.
func fakeAppleGit(t *testing.T, find func(context.Context) (string, error)) *int {
	t.Helper()
	calls := 0
	before, bound := findAppleGit, appleGitLookup
	findAppleGit = func(ctx context.Context, _, _ string) (string, error) { calls++; return find(ctx) }
	appleGitFound.path = ""
	t.Cleanup(func() { findAppleGit, appleGitLookup, appleGitFound.path = before, bound, "" })
	return &calls
}

// The lookup is asked once per Runner: a loaded machine pays for it once,
// not on every verification.
func TestAppleGitIsLookedUpOnce(t *testing.T) {
	git := filepath.Join(t.TempDir(), "git")
	if err := os.WriteFile(git, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	calls := fakeAppleGit(t, func(context.Context) (string, error) { return git, nil })
	for range 3 {
		if got, err := appleGit("", ""); err != nil || got != git {
			t.Fatalf("%q %v", got, err)
		}
	}
	if *calls != 1 {
		t.Fatalf("xcrun asked %d times", *calls)
	}
	// The developer tools changed under the Runner: it looks again.
	if err := os.Remove(git); err != nil {
		t.Fatal(err)
	}
	_, _ = appleGit("", "")
	if *calls != 2 {
		t.Fatalf("a Git that is gone was kept: %d lookups", *calls)
	}
}

// A lookup that does not answer in time fails the verification with its
// cause. Before, it was skipped silently and every git command in the sandbox
// failed with "unable to load libxcrun" (CI, on a loaded runner).
func TestAppleGitThatDoesNotAnswerIsAnError(t *testing.T) {
	fakeAppleGit(t, func(ctx context.Context) (string, error) { <-ctx.Done(); return "", ctx.Err() })
	appleGitLookup = time.Nanosecond
	if _, err := appleGit("", ""); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("a lookup out of time: %v", err)
	}
}

// No developer tools: no Git to give the sandbox, and verification still runs.
func TestNoAppleGitIsNoGit(t *testing.T) {
	calls := fakeAppleGit(t, func(context.Context) (string, error) { return "", errors.New("xcrun: error: unable to find utility") })
	for range 2 {
		if got, err := appleGit("", ""); err != nil || got != "" {
			t.Fatalf("%q %v", got, err)
		}
	}
	if *calls != 2 {
		t.Fatalf("a missing Git is asked about again (it may be installed meanwhile): %d", *calls)
	}
}
