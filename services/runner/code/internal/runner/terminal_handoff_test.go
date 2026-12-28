package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

func TestInteractiveCommandHandsPTYToOwner(t *testing.T) {
	b, err := New(Config{State: t.TempDir(), WorktreeRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, err := b.Collections.Create(ctx, "interactive", collections.Spec{Name: "Interactive"})
	if err != nil {
		t.Fatal(err)
	}
	spool, err := journal.Open(filepath.Join(t.TempDir(), "events.jsonl"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	e := &Execution{
		ID: "fixture-execution", Cwd: c.Root, CollectionID: c.ID, spool: spool,
		Options: accounts.Options{Permission: "ask"},
		Env:     []string{"PATH=/usr/bin:/bin", "LAZYBOX_V2_ENDPOINT=private", "FIXTURE=present"},
	}
	type response struct {
		body string
		err  error
	}
	start := func(after uint64, agentInput, agentRead bool) (agent.Event, <-chan response) {
		t.Helper()
		done := make(chan response, 1)
		args, err := json.Marshal(map[string]any{"action": "interactive", "agentInput": agentInput, "agentRead": agentRead, "argv": []string{
			"/bin/sh", "-c", `test -t 0 && test -t 1 && test -z "${LAZYBOX_V2_ENDPOINT+x}" && test "$FIXTURE" = present || exit 1
printf 'enter code: '
IFS= read -r line
test "$line" = typedmarker && test "$1" = 'literal $(false)' || exit 2
exit 23`, "fixture", "literal $(false)",
		}})
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			body, err := b.toolWithEnv(ctx, e, agent.CommandTool, args, nil)
			done <- response{body, err}
		}()
		record, err := spool.Next(ctx, after)
		if err != nil {
			t.Fatal(err)
		}
		wantStatus := "pending"
		if e.Options.Permission == "yolo" {
			wantStatus = "running"
		}
		var ev agent.Event
		if err := json.Unmarshal(record.Value, &ev); err != nil || ev.Type != "terminal_handoff" || ev.Status != wantStatus {
			t.Fatalf("expected handoff request, got %s (%v)", record.Value, err)
		}
		return ev, done
	}
	pending, rejected := start(0, false, false)
	if ids := b.PendingTerminalHandoffs(e); len(ids) != 1 || ids[0] != pending.RequestID {
		t.Fatalf("missing terminal approval in session attention: %v", ids)
	}
	if ids := b.PendingTerminalHandoffs(&Execution{ID: "another"}); len(ids) != 0 {
		t.Fatalf("approval in another conversation: %v", ids)
	}
	if len(b.Terminals.List(c.ID)) != 0 {
		t.Fatal("approval must precede launch")
	}
	if _, err := b.DecideTerminalHandoff(pending.RequestID, false, false, false); err != nil {
		t.Fatal(err)
	}
	if result := <-rejected; result.err != nil || result.body != `{"status":"declined"}` {
		t.Fatalf("declined response: %+v", result)
	}
	if _, err := b.DecideTerminalHandoff(pending.RequestID, true, false, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("declined request could still launch: %v", err)
	}
	pending, accepted := start(2, false, false)
	terminal, err := b.DecideTerminalHandoff(pending.RequestID, true, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if retried, err := b.DecideTerminalHandoff(pending.RequestID, true, false, false); err != nil || retried != terminal {
		t.Fatalf("retry did not return the same terminal: %v", err)
	}
	if ids := b.PendingTerminalHandoffs(e); len(ids) != 0 {
		t.Fatalf("accepted terminal still requests attention: %v", ids)
	}
	id := terminal.Status().ID
	checkPrivate := func(tid string, responses <-chan response, after uint64) {
		t.Helper()
		select {
		case r := <-responses:
			if r.err != nil || !strings.Contains(r.body, tid) || !strings.Contains(r.body, "waiting_for_person") {
				t.Fatalf("launch: %+v", r)
			}
		case <-ctx.Done():
			t.Fatal("private launch blocked on terminal input")
		}
		if _, err := b.interactiveTerminalIO(ctx, e, "interactive_write", tid, "unexpected", 0); err == nil {
			t.Fatal("private write allowed")
		}
		if _, err := b.interactiveTerminalIO(ctx, &Execution{ID: "other", CollectionID: c.ID}, "interactive_read", tid, "", 0); err == nil {
			t.Fatal("foreign read allowed")
		}
		term, err := b.Terminals.Get(tid)
		if err != nil {
			t.Fatal(err)
		}
		var offset uint64
		for term.Status().HandoffPrompt != "enter code:" {
			data, from, _, err := term.Next(ctx, offset)
			if err != nil {
				t.Fatal(err)
			}
			offset = from + uint64(len(data))
		}
		read := func() map[string]any {
			r, err := b.interactiveTerminalIO(ctx, e, "interactive_read", tid, "", 0)
			if err != nil {
				t.Fatal(err)
			}
			data, _ := json.Marshal(r)
			if strings.Contains(string(data), "enter code") || strings.Contains(string(data), "typedmarker") || r.(map[string]any)["output"] != "[private terminal output redacted]" {
				t.Fatal("private output leaked")
			}
			return r.(map[string]any)
		}
		if r := read(); r["done"] != false || r["id"] != tid {
			t.Fatalf("running: %v", r)
		}
		if err := term.Write([]byte("typedmarker\n")); err != nil {
			t.Fatal(err)
		}
		if _, err := spool.Next(ctx, after); err != nil {
			t.Fatal(err)
		}
		if !term.Status().HandoffInputReceived || term.Status().HandoffPrompt != "" {
			t.Fatal("echo retained")
		}
		r := read()
		if r["done"] != true || r["exitCode"].(*int) == nil || *r["exitCode"].(*int) != 23 {
			t.Fatalf("exit: %v", r)
		}
		path, _ := r["outputPath"].(string)
		body, err := os.ReadFile(path)
		if err != nil || strings.Contains(string(body), "typedmarker") || !strings.Contains(string(body), tid) {
			t.Fatalf("receipt: %q %v", body, err)
		}
	}
	if _, err := os.Stat(b.TerminalEndpoint(id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("handoff got an endpoint: %v", err)
	}
	if _, _, err := b.TerminalScope(b.terminalToken(id)); err == nil {
		t.Fatal("handoff credential was accepted")
	}
	checkPrivate(id, accepted, 4)
	// Older clients see the original argv array and approve only a private terminal.
	pending, legacy := start(5, true, false)
	var argv []string
	if !pending.TerminalAgentInput || json.Unmarshal(pending.Data, &argv) != nil || len(argv) == 0 {
		t.Fatal("incompatible handoff proposal")
	}
	private, err := b.DecideTerminalHandoff(pending.RequestID, true, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.interactiveTerminalIO(ctx, e, "interactive_write", private.Status().ID, "unexpected", 0); err == nil {
		t.Fatal("old client granted agent input")
	}
	if err := private.SetPersonControls(false); err == nil {
		t.Fatal("private terminal permitted transfer")
	}
	checkPrivate(private.Status().ID, legacy, 7)
	e.Options.Permission = "yolo"
	running, autoPrivate := start(8, false, false)
	checkPrivate(running.Text, autoPrivate, 9)
	e.Options.Permission = "ask"
	pending, observer := start(10, false, true)
	if !pending.TerminalAgentRead || pending.TerminalAgentInput {
		t.Fatal("wrong sharing proposal")
	}
	observed, err := b.DecideTerminalHandoff(pending.RequestID, true, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if r := <-observer; r.err != nil || !strings.Contains(r.body, "observer") {
		t.Fatalf("observer: %+v", r)
	}
	oid := observed.Status().ID
	if _, err := b.interactiveTerminalIO(ctx, e, "interactive_write", oid, "wrong", 0); err == nil || observed.SetPersonControls(false) == nil {
		t.Fatal("observer gained keyboard")
	}
	r, err := b.interactiveTerminalIO(ctx, e, "interactive_read", oid, "", 0)
	if err != nil || !strings.Contains(r.(map[string]any)["output"].(string), "enter code:") {
		t.Fatalf("observer read %v %v", r, err)
	}
	if err := observed.Write([]byte("typedmarker\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := spool.Next(ctx, 12); err != nil {
		t.Fatal(err)
	}
	e.Options.Permission = "yolo"
	running, shared := start(13, true, false)
	terminal, err = b.Terminals.Get(running.Text)
	if err != nil {
		t.Fatal(err)
	}
	result := <-shared
	var opened struct{ ID string }
	if result.err != nil || json.Unmarshal([]byte(result.body), &opened) != nil || opened.ID != terminal.Status().ID {
		t.Fatalf("shared terminal: %+v", result)
	}
	call := func(execution *Execution, action, input string, offset uint64) (string, error) {
		args, _ := json.Marshal(map[string]any{"action": action, "input": input, "offset": offset, "id": opened.ID})
		return b.toolWithEnv(ctx, execution, agent.CommandTool, args, nil)
	}
	if _, err := call(&Execution{ID: "other", CollectionID: c.ID}, "interactive_write", "wrong\n", 0); err == nil {
		t.Fatal("another execution could type")
	}
	var output strings.Builder
	var offset uint64
	for !strings.Contains(output.String(), "enter code:") {
		result, err := call(e, "interactive_read", "", offset)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Output string
			Offset uint64
		}
		if err := json.Unmarshal([]byte(result), &page); err != nil {
			t.Fatal(err)
		}
		offset = page.Offset
		output.WriteString(page.Output)
	}
	if err := terminal.Write([]byte("wrong")); err == nil {
		t.Fatal("person typed before takeover")
	}
	if err := terminal.SetPersonControls(true); err != nil {
		t.Fatal(err)
	}
	if _, err := call(e, "interactive_write", "wrong", 0); err == nil {
		t.Fatal("agent typed after takeover")
	}
	if err := terminal.SetPersonControls(false); err != nil {
		t.Fatal(err)
	}
	continued := &Execution{ID: "resumed", CollectionID: c.ID}
	continued.Saved.ConversationID = e.ID
	if _, err := call(continued, "interactive_write", "typedmarker\n", 0); err != nil {
		t.Fatal(err)
	}
	status, err := terminal.Wait(ctx)
	if err != nil || status.ExitCode == nil || *status.ExitCode != 23 {
		t.Fatalf("agent input: %+v, %v", status, err)
	}
}
