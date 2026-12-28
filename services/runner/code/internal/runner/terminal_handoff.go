package runner

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/atomicfile"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/terminals"
)

type terminalHandoff struct {
	executionID           string
	mu                    sync.Mutex
	decided               chan struct{}
	ctx                   context.Context
	collectionID          string
	cwd                   string
	argv                  []string
	env                   []string
	terminal              *terminals.Terminal
	conversation          string
	agentInput, agentRead bool
	rejected              bool
}

func (b *Bench) requestTerminalHandoff(ctx context.Context, e *Execution, argv []string, cwd string, env []string, agentInput, agentRead bool) (any, error) {
	if e.CollectionID == "" || e.Options.Permission == "read-only" || e.Options.Workflow == "plan" || agent.IsAssistant(e.Purpose) {
		return nil, errors.New("interactive commands require a writable workspace conversation")
	}
	data, err := json.Marshal(argv)
	if err != nil {
		return nil, err
	}
	if len(argv) == 0 || argv[0] == "" || strings.HasPrefix(argv[0], "-") || len(data) > 8192 || strings.ContainsRune(strings.Join(argv, ""), 0) {
		return nil, errors.New("interactive commands require executable arguments of at most 8 KiB")
	}
	dir, err := commandDir(e.Cwd, cwd)
	if err != nil {
		return nil, err
	}
	if env == nil {
		env = e.Env
	}
	approval, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	id := rand.Text()
	h := &terminalHandoff{
		executionID: e.ID, decided: make(chan struct{}), ctx: approval, collectionID: e.CollectionID,
		cwd: dir, argv: argv, env: terminals.Environment(env, e.CollectionID),
	}
	if e.ID == "" || (agentInput && agentRead) {
		return nil, errors.New("interactive commands require an execution and at most one sharing mode")
	}
	h.conversation, h.agentInput, h.agentRead = conversationOf(e), agentInput, agentRead
	var runningData json.RawMessage
	record := func(status, text string, data json.RawMessage) error {
		return b.Record(e, agent.Event{Type: "terminal_handoff", RequestID: id, Name: e.CollectionID, Status: status, TerminalAgentInput: agentInput, TerminalAgentRead: agentRead, Text: text, Data: data})
	}
	if e.Options.Permission == "yolo" {
		if _, err := b.startTerminalHandoff(h, agentInput, agentRead); err != nil {
			return nil, err
		}
		runningData, _ = json.Marshal(map[string]any{"cwd": dir, "argv": argv})
	} else {
		b.terminalHandoffs.Store(id, h)
		defer b.terminalHandoffs.Delete(id)
		if err := record("pending", dir, data); err != nil {
			return nil, err
		}
		select {
		case <-h.decided:
		case <-approval.Done():
		case <-b.ctx.Done():
		}
	}
	// If approval won the race with the deadline, the terminal already exists.
	// Take the same lock as the owner decision before reading the outcome.
	cancel()
	h.mu.Lock()
	terminal, rejected := h.terminal, h.rejected
	h.mu.Unlock()
	if terminal == nil {
		status := "expired"
		if rejected {
			status = "declined"
		}
		_ = record(status, "", nil)
		return map[string]string{"status": status}, nil
	}
	spec := terminal.Status().Spec
	agentInput, agentRead = spec.AgentConversation != "", spec.AgentRead
	_ = record("running", terminal.Status().ID, runningData)
	go func() {
		if result, err := terminal.Wait(b.ctx); err == nil {
			_ = record("finished", result.ID, nil)
		}
	}()
	return b.interactiveStatus(e, terminal.Status()), nil
}

// PendingTerminalHandoffs supplies live approval IDs for inbox and notification
// snapshots. The command and its arguments stay in the conversation.
func (b *Bench) PendingTerminalHandoffs(e *Execution) []string {
	var ids []string
	b.terminalHandoffs.Range(func(key, value any) bool {
		h := value.(*terminalHandoff)
		if h.executionID == e.ID {
			h.mu.Lock()
			if h.terminal == nil && !h.rejected && h.ctx.Err() == nil {
				ids = append(ids, key.(string))
			}
			h.mu.Unlock()
		}
		return true
	})
	sort.Strings(ids)
	return ids
}

// DecideTerminalHandoff is called by the owner after reviewing the proposed
// argv. The approval starts exactly that command under a PTY, without either the owner or the agent's Runner credential.
func (b *Bench) DecideTerminalHandoff(id string, accept, allowAgentInput, allowAgentRead bool) (*terminals.Terminal, error) {
	value, ok := b.terminalHandoffs.Load(id)
	if !ok {
		return nil, os.ErrNotExist
	}
	h := value.(*terminalHandoff)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.terminal != nil && accept {
		return h.terminal, nil
	}
	if h.terminal != nil || h.rejected || h.ctx.Err() != nil || b.ctx.Err() != nil {
		return nil, os.ErrNotExist
	}
	if !accept {
		h.rejected = true
		close(h.decided)
		return nil, nil
	}
	return b.startTerminalHandoff(h, allowAgentInput, allowAgentRead)
}

func (b *Bench) startTerminalHandoff(h *terminalHandoff, allowAgentInput, allowAgentRead bool) (*terminals.Terminal, error) {
	if err := h.ctx.Err(); err != nil {
		return nil, err
	}
	if err := b.ctx.Err(); err != nil {
		return nil, err
	}
	b.terminalStart.Lock()
	defer b.terminalStart.Unlock()
	c, err := b.Collections.Get(h.collectionID)
	if err != nil {
		return nil, err
	}
	if c.State != "ready" {
		return nil, errors.New("workspace is not ready")
	}
	dir, err := commandDir(c.Root, h.cwd)
	if err != nil {
		return nil, err
	}
	// Use a fixed exec wrapper to resolve the executable under the
	// conversation's PATH and pass each argument literally.
	var conversation string
	if allowAgentInput && h.agentInput {
		conversation = h.conversation
	}
	t, err := b.Terminals.Start(terminals.Spec{
		CollectionID: h.collectionID, Cwd: dir, Title: "Interactive command",
		HandoffConversation: h.conversation, AgentRead: allowAgentRead && h.agentRead, AgentConversation: conversation, Place: terminals.InteractiveCommandPlace, Shell: "/bin/sh", Env: h.env, Cols: 100, Rows: 30,
		Args: append([]string{"-c", `exec "$@"`, "lazybox"}, h.argv...),
	}, "")
	if err != nil {
		return nil, err
	}
	h.terminal = t
	close(h.decided)
	return t, nil
}

func (b *Bench) interactiveTerminalIO(ctx context.Context, e *Execution, action, id, input string, offset uint64) (any, error) {
	t, err := b.Terminals.Get(id)
	if err != nil {
		return nil, err
	}
	spec := t.Status().Spec
	if e.ID == "" || (spec.HandoffConversation != conversationOf(e) && spec.AgentConversation != conversationOf(e)) || spec.CollectionID != e.CollectionID || spec.Place != terminals.InteractiveCommandPlace || e.Options.Permission == "read-only" || e.Options.Workflow == "plan" || agent.IsAssistant(e.Purpose) {
		return nil, errors.New("this terminal requires agent input approval for this writable conversation; check the existing terminal before starting another command")
	}
	if action == "interactive_write" {
		if spec.AgentConversation == "" {
			return nil, errors.New("only the person can type in this terminal")
		}
		if len(input) == 0 {
			return nil, errors.New("terminal input is empty")
		}
		if err := t.WriteAgent([]byte(input)); err != nil {
			return nil, err
		}
		return map[string]int{"written": len(input)}, nil
	}
	if spec.AgentConversation == "" && !spec.AgentRead {
		return b.interactiveStatus(e, t.Status()), nil
	}
	read, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	output, from, status, err := t.Next(read, offset)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, context.DeadlineExceeded) {
		return nil, err
	}
	next := from + uint64(len(output))
	return map[string]any{
		"id": id, "keyboardControl": status.Spec.KeyboardControl(), "output": string(output), "offset": next, "truncated": from > offset,
		"done": status.Done && next >= status.Offset, "exitCode": status.ExitCode,
		"signal": status.Signal, "error": status.Error,
	}, nil
}

// Private PTYs can echo keystrokes or transform them into other secrets.
// Never copy their bytes to agent results or files. Keep a status receipt
// alongside the conversation's other command output for later verification.
func (b *Bench) interactiveStatus(e *Execution, s terminals.Status) map[string]any {
	control := s.Spec.KeyboardControl()
	state := "running"
	if s.Done {
		state = "finished"
	} else if control != "agent" && !s.HandoffInputReceived {
		state = "waiting_for_person"
	}
	out := map[string]any{"id": s.ID, "status": state, "done": s.Done, "keyboardControl": control, "exitCode": s.ExitCode, "signal": s.Signal, "error": s.Error}
	if control == "private" {
		out["output"] = "[private terminal output redacted]"
		if s.Done {
			dir := filepath.Join(b.Config.OutputRoot, e.ID)
			path := filepath.Join(dir, "interactive-"+s.ID+".json")
			data, err := json.Marshal(out)
			if err == nil {
				err = os.MkdirAll(dir, 0700)
			}
			if err == nil {
				err = atomicfile.WriteFile(path, data)
			}
			if err == nil {
				out["outputPath"] = path
			} else {
				out["receiptError"] = err.Error()
			}
		}
	}
	return out
}
