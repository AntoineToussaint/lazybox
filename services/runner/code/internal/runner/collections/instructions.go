package collections

import (
	"errors"
	"os"
	"path/filepath"
)

const instructionsFile = "AGENTS.md"

// SetInstructionsLink reconciles the Runner-managed AGENTS.md symlink in
// existing workspaces and records the setting for future provisioning.
func (m *Manager) SetInstructionsLink(target string, enabled bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.instructionsLink, m.instructionsEnabled = target, enabled
	for _, c := range m.List() {
		if c.State == "ready" || !enabled {
			m.syncInstructionsLink(c)
		}
	}
}

func (m *Manager) syncInstructionsLink(c Collection) {
	if m.instructionsLink == "" {
		return
	}
	if !m.instructionsEnabled {
		_ = removeInstructionsLink(c, m.instructionsLink)
		return
	}
	if resolved, err := filepath.EvalSymlinks(c.Root); err != nil || resolved != c.Root {
		return
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return
	}
	defer root.Close()
	// Exclusive creation keeps any pre-existing file or symlink intact.
	_ = root.Symlink(m.instructionsLink, instructionsFile)
}

func hasInstructionsLink(c Collection, target string) bool {
	link, err := os.Readlink(filepath.Join(c.Root, instructionsFile))
	return target != "" && err == nil && link == target
}

func removeInstructionsLink(c Collection, target string) error {
	if target == "" {
		return nil
	}
	if resolved, err := filepath.EvalSymlinks(c.Root); err != nil || resolved != c.Root {
		return nil
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return err
	}
	defer root.Close()
	if link, err := root.Readlink(instructionsFile); err == nil && link == target {
		if err := root.Remove(instructionsFile); !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (m *Manager) instructionsLinkTarget() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.instructionsLink
}
