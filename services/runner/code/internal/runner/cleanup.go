package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
)

// StopExecution closes the provider and cancels/waits for every Runner-owned
// command. Pipe producers are not owned processes and cannot be assumed stopped.
func (b *Bench) StopExecution(ctx context.Context, id string) error {
	e, err := b.Get(id)
	if err != nil {
		return err
	}
	if e.RecoveryRequired {
		return errors.New("previous process ownership is unconfirmed; reconcile before cleanup")
	}
	if err = e.Engine.Close(); err != nil {
		return err
	}
	e.activity.Lock()
	defer e.activity.Unlock()
	for _, status := range b.Commands.List(id) {
		if status.CleanupUnconfirmed() {
			return errors.New("command cleanup is unconfirmed; reconcile before releasing workspace resources")
		}
		if status.Done {
			continue
		}
		command, err := b.Commands.Get(status.ID)
		if err != nil {
			return err
		}
		if err = command.Cancel(); err != nil {
			return err
		}
		wait, cancel := context.WithTimeout(ctx, 10*time.Second)
		state, err := command.Wait(wait)
		cancel()
		if err != nil {
			return err
		}
		if state.CleanupUnconfirmed() {
			return errors.New("command cleanup is unconfirmed; reconcile before releasing workspace resources")
		}
	}
	return nil
}
func (b *Bench) DeleteWorkspace(ctx context.Context, id, name string, discard, stop, keepArtifacts bool) (collections.Collection, error) {
	if b.Collections == nil {
		return collections.Collection{}, errors.New("workspaces unavailable")
	}
	c, err := b.Collections.BeginDeletion(ctx, id, name, discard, stop, keepArtifacts, b.Active)
	if err != nil {
		return c, err
	}
	if c.State == "deleted" {
		// A retry after deletion finished: only what may have been left behind.
		if b.Artifacts != nil {
			err = b.Artifacts.FinishWorkspaceDeletion(id, c.KeepArtifacts)
		}
		return c, err
	}
	// Actions stop and archive scripts run while the worktrees still exist.
	if err = b.workspaceDeleting(ctx, c); err != nil {
		return c, err
	}
	for _, id := range c.OwnerExecutionIDs {
		if b.Active(id) {
			if err = b.StopExecution(ctx, id); err != nil {
				return c, err
			}
		}
	}
	// A shell must not keep running in a directory that is about to go, and
	// its credential must not outlive the workspace.
	if b.Terminals != nil {
		for _, t := range b.Terminals.List(id) {
			// An extension's command runs in the home folder, for the whole Runner.
			if t.Spec.Place == terminals.ExtensionRunPlace {
				continue
			}
			if err = b.CloseTerminal(ctx, t.ID); err != nil {
				return c, err
			}
		}
	}
	if err = b.removeWorkspaceOutput(id); err != nil {
		return c, err
	}
	c, err = b.Collections.FinishDeletion(ctx, id, discard, b.Active)
	if err == nil && c.State == "deleted" && b.runtime != nil {
		// The port block is free for the next workspace.
		err = b.runtime.forget(id)
	}
	if err == nil && c.State == "deleted" {
		// Its delivered pull requests stay as history; its mentions go.
		b.itemsWorkspaceGone(id, c.Name)
	}
	if err == nil && c.State == "deleted" && b.Artifacts != nil {
		err = b.Artifacts.FinishWorkspaceDeletion(id, c.KeepArtifacts)
	}
	return c, err
}

// RemoveWorkspaceRepository removes one clean worktree while preserving the workspace.
func (b *Bench) RemoveWorkspaceRepository(ctx context.Context, id, name string) (collections.Collection, error) {
	if b.Collections == nil {
		return collections.Collection{}, errors.New("workspaces unavailable")
	}
	if b.runtime != nil {
		b.runtime.control.Lock()
		defer b.runtime.control.Unlock()
	}
	b.terminalStart.Lock()
	defer b.terminalStart.Unlock()
	if err := b.workspaceWritersStopped(id); err != nil {
		return collections.Collection{}, err
	}
	forgetRuntime := func() error {
		if b.runtime == nil {
			return nil
		}
		return b.runtime.update(id, func(record *runtimeRecord) {
			delete(record.Setup, name)
			delete(record.Archive, name)
			delete(record.Files, name)
			for key := range record.Actions {
				if strings.HasPrefix(key, name+"/") {
					delete(record.Actions, key)
				}
			}
		})
	}
	c, err := b.Collections.RemoveRepositoryMember(ctx, id, name, b.Active, forgetRuntime)
	var owner *collections.ActiveRepositoryRemovalOwner
	if errors.As(err, &owner) {
		if execution, getErr := b.Get(owner.ExecutionID); getErr == nil {
			title := firstOf(execution.Saved.DisplayTitle, execution.Engine.Snapshot().Title, execution.Saved.Title)
			if title != "" {
				return c, fmt.Errorf("Open %q in this workspace and choose End session, then retry repository removal", title)
			}
		}
	}
	return c, err
}

// workspaceWritersStopped is called with the action and terminal-start locks held.
func (b *Bench) workspaceWritersStopped(id string) error {
	if b.Terminals != nil {
		for _, terminal := range b.Terminals.List(id) {
			// An extension's command runs in the home folder, not in the workspace.
			if !terminal.Done && terminal.Spec.Place != terminals.ExtensionRunPlace {
				return errors.New("close active workspace terminals before changing a repository checkout")
			}
		}
	}
	for _, command := range b.Commands.ListWorkspace(id) {
		if !command.Done || command.CleanupUnconfirmed() {
			return errors.New("stop active workspace actions and commands before changing a repository checkout")
		}
	}
	return nil
}

func (b *Bench) RepairWorkspaceMember(ctx context.Context, id, name string, fromBase bool) (collections.Collection, error) {
	if b.Collections == nil {
		return collections.Collection{}, errors.New("workspaces unavailable")
	}
	if b.runtime != nil {
		b.runtime.control.Lock()
		defer b.runtime.control.Unlock()
	}
	b.terminalStart.Lock()
	defer b.terminalStart.Unlock()
	if err := b.workspaceWritersStopped(id); err != nil {
		return collections.Collection{}, err
	}
	return b.Collections.RepairMember(ctx, id, name, fromBase, b.Active)
}
