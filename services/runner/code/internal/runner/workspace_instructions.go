package runner

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/power"
)

const WorkspaceInstructionsConfig = "extensions/workspace-instructions"
const instructionsFile = "AGENTS.md"
const instructionsLimit = 64 << 10

type workspaceInstructionStatus struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type WorkspaceInstructions struct {
	Mode       string                       `json:"mode"`
	Path       string                       `json:"path"`
	Text       string                       `json:"text"`
	Linked     int                          `json:"linked"`
	Skipped    []string                     `json:"skipped"`
	Problem    string                       `json:"problem"`
	Workspaces []workspaceInstructionStatus `json:"workspaces"`
}

func (b *Bench) workspaceInstructionsEnabled() bool {
	if b.Collections == nil || b.Extensions() == nil {
		return false
	}
	ext, ok := b.Extensions().Snapshot().Find("workspace-instructions")
	grants, _ := ext.Effective()
	return ok && ext.Runs() && power.HasGrant(grants, power.GrantWorkspaceInstructions)
}

func (b *Bench) instructionsPaths() (pointer, managed string) {
	dir := filepath.Join(b.Config.State, "workspace-instructions")
	return filepath.Join(dir, "source"), filepath.Join(dir, instructionsFile)
}

func readWorkspaceInstructions(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > instructionsLimit {
		return "", errors.New("choose a regular Markdown file of at most 64 KiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, instructionsLimit+1))
	if len(data) > instructionsLimit {
		return "", errors.New("workspace instructions exceed 64 KiB")
	}
	return string(data), err
}

// WorkspaceInstructionsDoc is exposed through the owner's configuration API.
func (b *Bench) WorkspaceInstructionsDoc() (power.ConfigDoc, bool) {
	if !b.workspaceInstructionsEnabled() {
		return power.ConfigDoc{}, false
	}
	pointer, managed := b.instructionsPaths()
	state := WorkspaceInstructions{Workspaces: []workspaceInstructionStatus{}}
	if path, err := os.Readlink(pointer); err == nil {
		state.Path, state.Mode = path, "link"
		if path == managed {
			state.Mode = "managed"
		}
		text, err := readWorkspaceInstructions(pointer)
		if err != nil {
			state.Problem = err.Error()
		} else if state.Mode == "managed" {
			state.Text = text
		}
		for _, c := range b.Collections.List() {
			result := workspaceInstructionStatus{ID: c.ID, Name: c.Name}
			path := filepath.Join(c.Root, instructionsFile)
			if c.State != "ready" {
				result.Status, result.Detail = "pending", "Workspace state: "+c.State
			} else if target, err := os.Readlink(path); err == nil && target == pointer {
				if state.Problem != "" {
					result.Status, result.Detail = "unavailable", "Shared source is unreadable"
				} else {
					result.Status = "linked"
					state.Linked++
				}
			} else {
				result.Status = "skipped"
				if _, err := os.Lstat(path); err == nil {
					result.Detail = "Existing AGENTS.md kept"
				} else {
					result.Detail = "Could not create the link"
				}
				state.Skipped = append(state.Skipped, c.Name)
			}
			state.Workspaces = append(state.Workspaces, result)
		}
	}
	if state.Mode != "managed" {
		state.Text, _ = readWorkspaceInstructions(managed)
	}
	return power.ConfigDoc{Name: WorkspaceInstructionsConfig, Kind: "workspace-instructions", Path: managed, Exists: state.Mode != "", Value: state}, true
}

func (b *Bench) SaveWorkspaceInstructions(input WorkspaceInstructions) error {
	b.power.instructionsMu.Lock()
	defer b.power.instructionsMu.Unlock()
	if !b.workspaceInstructionsEnabled() {
		return errors.New("enable the Workspace instructions extension on a Runner with workspaces")
	}
	pointer, managed := b.instructionsPaths()
	if err := os.MkdirAll(filepath.Dir(pointer), 0700); err != nil {
		return err
	}
	var source string
	switch input.Mode {
	case "link":
		source = filepath.Clean(strings.TrimSpace(input.Path))
		if !filepath.IsAbs(source) {
			return errors.New("enter an absolute file path on this Runner")
		}
		resolved, err := filepath.EvalSymlinks(source)
		if err != nil {
			return err
		}
		if resolved == managed {
			return errors.New("choose Write in Lazybox to use the managed file")
		}
		for _, c := range b.Collections.List() {
			if rootFile := filepath.Join(c.Root, instructionsFile); source == rootFile || resolved == rootFile {
				return errors.New("choose a shared source outside the workspace root AGENTS.md")
			}
		}
		source = resolved
		if _, err := readWorkspaceInstructions(source); err != nil {
			return err
		}
	case "managed":
		source = managed
		if len(input.Text) > instructionsLimit {
			return errors.New("workspace instructions exceed 64 KiB")
		}
		if err := atomicfile.WriteFile(managed, []byte(input.Text)); err != nil {
			return err
		}
	default:
		return errors.New("choose an existing file or write instructions in Lazybox")
	}
	temp, err := os.MkdirTemp(filepath.Dir(pointer), ".source-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	link := filepath.Join(temp, "source")
	if err = os.Symlink(source, link); err != nil {
		return err
	}
	if err = os.Rename(link, pointer); err != nil {
		return err
	}
	b.reconcileWorkspaceInstructions()
	return nil
}

// Only links targeting the plugin's private pointer belong to the plugin.
// The pointer makes changing the shared source one atomic filesystem operation.
func (b *Bench) ReconcileWorkspaceInstructions() {
	b.power.instructionsMu.Lock()
	defer b.power.instructionsMu.Unlock()
	b.reconcileWorkspaceInstructions()
}

func (b *Bench) reconcileWorkspaceInstructions() {
	if b.Collections == nil {
		return
	}
	pointer, _ := b.instructionsPaths()
	_, err := os.Readlink(pointer)
	b.Collections.SetInstructionsLink(pointer, b.workspaceInstructionsEnabled() && err == nil)
}

func (b *Bench) workspaceInstructionsBriefing(workspace string) string {
	if workspace == "" || !b.workspaceInstructionsEnabled() {
		return ""
	}
	c, err := b.Collections.Get(workspace)
	if err != nil {
		return ""
	}
	pointer, _ := b.instructionsPaths()
	if target, err := os.Readlink(filepath.Join(c.Root, instructionsFile)); err != nil || target != pointer {
		return ""
	}
	content, err := readWorkspaceInstructions(pointer)
	if err != nil || strings.TrimSpace(content) == "" {
		return ""
	}
	return fmt.Sprintf("## Shared workspace instructions (workspace root AGENTS.md)\n\n%s\n\nRead and follow each repository's applicable instructions when working in it.", strings.TrimSpace(content))
}
