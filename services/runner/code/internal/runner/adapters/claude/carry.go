package claude

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Claude keeps each conversation in its configuration directory, per account:
// CLAUDE_CONFIG_DIR/projects/<project>/<session>.jsonl, and beside it
// <session>/ with its sub-agents' transcripts and large tool results. The
// transcript holds no credentials (the account's sign-in lives elsewhere in
// that directory), and a session copied into another account's directory
// resumes there with its whole history, across organizations too (checked
// 2026-12-07 with Claude Code 2.1.333, signed thinking blocks included). Only
// those files move: nothing of either account's sign-in is read or written.

// sessionID is the form of a Claude session id: never a path.
var sessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{7,127}$`)

// Carry makes Claude session reference, kept in from's configuration
// directory, resumable from to's (agent.SessionCarrier). The source process
// must have exited: its transcript is complete. A copy already in to's
// directory, from an earlier switch away from it, is older and is replaced.
func (Adapter) Carry(from, to agent.Open, reference string) (string, error) {
	if !sessionID.MatchString(reference) {
		return "", errors.New("no Claude session to carry")
	}
	source, target := configDir(from.Env), configDir(to.Env)
	if source == "" || target == "" {
		return "", errors.New("both subscriptions need their own Claude configuration directory")
	}
	if filepath.Clean(source) == filepath.Clean(target) {
		return reference, nil
	}
	matches, err := filepath.Glob(filepath.Join(source, "projects", "*", reference+".jsonl"))
	if err != nil || len(matches) != 1 {
		return "", fmt.Errorf("Claude session %s not found in the previous subscription", reference)
	}
	project := filepath.Base(filepath.Dir(matches[0]))
	into := filepath.Join(target, "projects", project)
	if err = os.MkdirAll(into, 0o700); err != nil {
		return "", err
	}
	// The sub-agents' transcripts first: a transcript that is found resumes
	// with them.
	if dir := filepath.Join(filepath.Dir(matches[0]), reference); isDir(dir) {
		if err = copyTree(dir, filepath.Join(into, reference)); err != nil {
			return "", err
		}
	}
	if err = copyFile(matches[0], filepath.Join(into, reference+".jsonl")); err != nil {
		return "", err
	}
	return reference, nil
}

func configDir(env []string) string {
	for _, entry := range env {
		if dir, ok := strings.CutPrefix(entry, "CLAUDE_CONFIG_DIR="); ok {
			return dir
		}
	}
	return ""
}

func isDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

// copyTree copies the regular files under source into target, replacing it
// whole; links and other special files are skipped.
func copyTree(source, target string) error {
	staging := target + ".carrying"
	if err := os.RemoveAll(staging); err != nil {
		return err
	}
	err := filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		to := filepath.Join(staging, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o700)
		case d.Type().IsRegular():
			return copyFile(path, to)
		}
		return nil
	})
	if err == nil {
		if err = os.RemoveAll(target); err == nil {
			err = os.Rename(staging, target)
		}
	}
	if err != nil {
		os.RemoveAll(staging)
	}
	return err
}

// copyFile writes source's content to target through a temporary file, so a
// reader never sees part of it; owner-only, as Claude keeps it.
func copyFile(source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	staging := target + ".carrying"
	if err = os.WriteFile(staging, data, 0o600); err != nil {
		return err
	}
	if err = os.Rename(staging, target); err != nil {
		os.Remove(staging)
	}
	return err
}
