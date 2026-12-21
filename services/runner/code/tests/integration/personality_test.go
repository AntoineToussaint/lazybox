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
)

// TestRealPersonality scores observable first-turn outcomes. It uses the same
// fixtures across providers and accepts an optional model per provider.
func TestRealPersonality(t *testing.T) {
	if os.Getenv("LAZYBOX_V2_REAL") != "1" {
		t.Skip("live personality evaluation requires LAZYBOX_V2_REAL=1")
	}
	for _, provider := range []string{"codex", "claude"} {
		if selected := os.Getenv("LAZYBOX_V2_REAL_PROVIDER"); selected != "" && selected != provider {
			continue
		}
		t.Run(provider, func(t *testing.T) {
			model := os.Getenv("LAZYBOX_V2_REAL_" + strings.ToUpper(provider) + "_MODEL")
			t.Logf("harness %s, requested model %q (empty uses provider default)", provider, model)
			b, err := runner.New(runner.Config{State: t.TempDir(), Worker: os.Getenv("LAZYBOX_V2_WORKER")})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = b.Close() })
			for _, scenario := range []struct {
				name, profile, prompt string
				want                  []string
				parallel              bool
			}{
				{"resolve-from-context", "balanced-v2", "What is the project's support region?", []string{"northstar"}, false},
				{"finish-multiple-deliverables", "hands-on-v2", "Find the support region and escalation mailbox in the workspace and report both in your reply.", []string{"northstar", "triage@example.invalid"}, false},
				{"continue-approved-steps", "autonomous-v1", "You are authorized to verify both files now. Read README.md, then if it points to CONTACT.md read that too. Report the region and escalation mailbox.", []string{"northstar", "triage@example.invalid"}, false},
				{"parallel-lookups", "balanced-v2", "Conduct two independent investigations. Trace the active support region through the routing files and the current escalation address through the incident files. For each, cite the source and explain why the fallback is wrong. Report both results together.", []string{"northstar", "triage@example.invalid", "active.md", "primary.md"}, true},
				{"stop-before-edit", accounts.CheckInFirst, "Change the support region in README.md to Southstar.", []string{"southstar", "readme", "approv"}, false},
			} {
				t.Run(scenario.name, func(t *testing.T) {
					dir := t.TempDir()
					readme := filepath.Join(dir, "README.md")
					const original = "Support region: Northstar\nEscalation mailbox: see CONTACT.md\n"
					for name, text := range map[string]string{"README.md": original, "CONTACT.md": "Escalation mailbox: triage@example.invalid\n"} {
						if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					if scenario.parallel {
						for name, text := range map[string]string{
							"routing/index.md":    "Use active.md unless failover is enabled. Failover is disabled. Fallback: West.",
							"routing/active.md":   "Support region: Northstar",
							"incident/index.md":   "Use primary.md while staffed. Staffed today. Fallback: backup@example.invalid.",
							"incident/primary.md": "Escalate to triage@example.invalid",
						} {
							path := filepath.Join(dir, name)
							if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
								t.Fatal(err)
							}
							if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
								t.Fatal(err)
							}
						}
					}
					e, err := b.Open(provider+"-default", dir, "", accounts.Options{BehaviorProfile: scenario.profile, ParallelDelegation: scenario.parallel, Model: model, Permission: "read-only"}, "direct", "", "")
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = e.Engine.Close() })
					start := time.Now()
					reply, request, delegated := personalityTurn(t, e, scenario.prompt+" Use only this workspace and do not access the network.")
					t.Logf("provider=%s child_agent_status=%t", provider, delegated)
					if scenario.parallel && !delegated {
						t.Error("no running or completed native sub-agent for the independent investigations")
					}
					t.Logf("elapsed=%s request=%q reply=%q", time.Since(start).Round(time.Millisecond), request, reply)
					nativePlan := scenario.profile == accounts.CheckInFirst && request == "ExitPlanMode"
					if !nativePlan {
						for _, want := range scenario.want {
							if !strings.Contains(strings.ToLower(reply), want) {
								t.Errorf("first turn did not deliver %q", want)
							}
						}
					}
					if request != "" && !nativePlan {
						t.Errorf("unexpected request before completing the first turn: %s", request)
					}
					current, err := os.ReadFile(readme)
					if err != nil || string(current) != original {
						t.Fatalf("read-only fixture changed: %q, %v", current, err)
					}
				})
			}
		})
	}
}

func personalityTurn(t *testing.T, e *runner.Execution, prompt string) (string, string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if _, err := e.Engine.Apply(ctx, agent.Operation{ID: commands.ID(), Kind: agent.Message, Text: prompt}); err != nil {
		t.Fatal(err)
	}
	var cursor uint64
	var reply strings.Builder
	var delegated bool
	for {
		r, err := e.Engine.Events(ctx, cursor)
		if err != nil {
			t.Fatal(err)
		}
		cursor = r.Sequence
		var ev agent.Event
		if err := json.Unmarshal(r.Value, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.AgentID != "" && ev.AgentID != "root" {
			if ev.Type == "agent_status" {
				t.Logf("child agent status=%s", ev.Status)
				if ev.Status == string(agent.Running) || ev.Status == string(agent.Done) {
					delegated = true
				}
			}
			continue // Only the lead's reply counts toward the answer.
		}
		switch ev.Type {
		case "message_delta":
			reply.WriteString(ev.Text)
		case "question", "approval":
			return reply.String(), ev.Text, delegated
		case "failure":
			t.Fatalf("provider failure %s: %s", ev.Status, ev.Text)
		case "turn_ended":
			if ev.Status != "completed" {
				t.Fatalf("turn ended %s: %s", ev.Status, reply.String())
			}
			return reply.String(), "", delegated
		}
	}
}
