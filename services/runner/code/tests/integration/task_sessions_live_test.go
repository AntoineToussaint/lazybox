package integration

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/sessionhost"
)

// TestRealTaskSessions sends six short billable turns per provider. Use the
// same prompts with Off as a positive control for cross-task recall. Require
// both the expected provider references and the right model answers.
func TestRealTaskSessions(t *testing.T) {
	if os.Getenv("LAZYBOX_V2_REAL") != "1" {
		t.Skip("live task sessions require LAZYBOX_V2_REAL=1")
	}
	selected := os.Getenv("LAZYBOX_V2_REAL_PROVIDER")
	if selected != "" && selected != "claude" && selected != "codex" {
		t.Fatalf("unknown provider %q", selected)
	}
	for _, provider := range []string{"codex", "claude"} {
		if selected != "" && selected != provider {
			continue
		}
		markerA, markerB := commands.ID()[:10], commands.ID()[:10]
		prompts := []string{
			"Task: parser migration\nRemember this trial marker: " + markerA + ". Reply with just the marker.",
			"Task: sidebar colors\nIf any trial marker was mentioned in an earlier message, reply with just that marker. Otherwise reply with just NONE. Either way, the new trial marker is " + markerB + ".",
			"Back to parser migration, reply with just the most recent trial marker from an earlier user message.",
		}
		for _, mode := range []string{"off", "sessions"} {
			t.Run(provider+"/"+mode, func(t *testing.T) {
				cfg := runner.Config{State: t.TempDir(), Worker: os.Getenv("LAZYBOX_V2_WORKER")}
				hosts := filepath.Join(cfg.State, "hosts")
				t.Cleanup(func() {
					ids, _ := sessionhost.Hosts(hosts)
					for _, id := range ids {
						_ = sessionhost.Stop(context.Background(), hosts, id)
					}
				})
				b, err := runner.New(cfg)
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if b != nil {
						_ = b.Close()
					}
				}()
				settings := b.Preferences.Snapshot()
				settings.Developer.Mode = "on"
				settings.StructuredMemory = mode
				settings.PlainTitles = true
				if err := b.Preferences.Save(settings); err != nil {
					t.Fatal(err)
				}
				opts := accounts.Options{Permission: "read-only", Model: os.Getenv("LAZYBOX_V2_REAL_" + strings.ToUpper(provider) + "_MODEL")}
				start := time.Now()
				e, err := b.OpenEmptyWorkspace(provider+"-default", opts, "direct")
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if e != nil {
						e.Engine.Close()
					}
				}()
				t.Logf("open=%s", time.Since(start).Round(time.Millisecond))
				var routes [3]string
				want := []string{markerA, markerA, markerB}
				if mode == "sessions" {
					routes = [3]string{"task_named", "task_started", "task_resumed"}
					want = []string{markerA, "NONE", markerA}
				}
				var cursor uint64
				var first string
				for i, prompt := range prompts {
					// Reattach while B is active. Returning to A tests the parked
					// reference, not merely the process that survived the restart.
					if i == 2 {
						id, before := e.ID, e.Engine.Snapshot().Reference
						if err := b.Detach(); err != nil {
							t.Fatal(err)
						}
						e = nil
						b, err = runner.New(cfg)
						if err != nil {
							t.Fatal(err)
						}
						if err := b.Adopt(t.Context()); err != nil {
							t.Fatal(err)
						}
						e, err = b.Get(id)
						if err != nil {
							t.Fatal(err)
						}
						if e.Engine.Snapshot().Reference != before {
							t.Fatal("active reference changed across restart")
						}
						t.Log("reattached before return")
					}
					start = time.Now()
					answer, route := taskSessionLiveTurn(t, e, &cursor, prompt+" No tools, files, memory writes or delegation.")
					ref := e.Engine.Snapshot().Reference
					if i == 0 {
						first = ref
					}
					same := ref == first
					t.Logf("turn=%d elapsed=%s route=%q same_as_first=%t expected_answer=%t", i+1, time.Since(start).Round(time.Millisecond), route, same, answer == want[i])
					if ref == "" || same != (mode == "off" || i != 1) {
						t.Fatal("incorrect native history")
					}
					if route != routes[i] {
						t.Fatal("wrong routing event")
					}
					if answer != want[i] {
						t.Error("model failed marker probe")
					}
				}
			})
		}
	}
}

func taskSessionLiveTurn(t *testing.T, e *runner.Execution, cursor *uint64, text string) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	receipt, err := e.Engine.Apply(ctx, agent.Operation{ID: commands.ID(), Kind: agent.Message, Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Delivery == "failed" {
		t.Fatal(receipt.Error)
	}
	var response strings.Builder
	var route string
	for {
		r, err := e.Engine.Events(ctx, *cursor)
		if err != nil {
			t.Fatal(err)
		}
		*cursor = r.Sequence
		var ev agent.Event
		if err := json.Unmarshal(r.Value, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.AgentID != "" && ev.AgentID != "root" {
			t.Fatal("unexpected subagent")
		}
		switch ev.Type {
		case "task_named", "task_session":
			route = ev.Status
		case "message_delta":
			response.WriteString(ev.Text)
		case "approval", "question", "tool_activity", "memory_route":
			t.Fatalf("unexpected %s", ev.Type)
		case "failure":
			t.Fatalf("provider failure %s: %s", ev.Status, ev.Text)
		case "turn_ended":
			if ev.Status != "completed" {
				t.Fatalf("turn ended %s", ev.Status)
			}
			return strings.TrimSpace(response.String()), route
		}
	}
}
