package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
)

// replayProvider models provider-side history by native reference. Only
// native opens and the actual Apply inputs establish the routing outcome.
type replayProvider struct {
	opened chan *agenttest.Session
	count  int
}

func (p *replayProvider) Open(ctx context.Context, o agent.Open) (agent.Session, error) {
	a := &agenttest.Adapter{}
	if _, err := a.Open(ctx, o); err != nil {
		return nil, err
	}
	p.count++
	if o.Resume == "" {
		a.Session.Ref = fmt.Sprintf("native-%d", p.count)
	}
	p.opened <- a.Session
	return a.Session, nil
}

func TestTaskSessionReplay(t *testing.T) {
	// Label each turn independently of the router. Include a follow-up,
	// a mention, a return cue, and an explicit return to a second task.
	type turn struct{ want, text string }
	manual := []turn{
		{"a", "Task: runner restart\nInspect journal recovery"},
		{"b", "Task: sidebar colors\nUpdate the selection style"},
		{"b", "Compare this with the runner restart status."},
		{"a", "Back to runner restart, what changed?"},
		{"a", "Yes, continue."},
		{"b", "Task: sidebar colors\nFinish the CSS."},
		{"c", "Task: runner launch\nProfile startup"},
		{"c", "Back to runner"},
		{"a", "Back to runner restart"},
	}
	natural := []turn{
		{"a", "Investigate runner restart"},
		{"b", "Update sidebar colors"},
		{"b", "Compare this with the runner restart status."},
		{"a", "Inspect runner restart"},
		{"a", "Yes, continue."},
		{"b", "Fix sidebar colors"},
		{"c", "Debug parser migration"},
		{"c", "Back to runner"},
		{"a", "Review runner restart"},
	}
	for _, provider := range []string{"claude", "codex"} {
		for _, scenario := range []struct {
			name, mode string
			turns      []turn
		}{
			{"manual/off", "off", manual}, {"manual/recall", "recall", manual}, {"manual/sessions", "sessions", manual},
			{"natural/off", "off", natural}, {"natural/auto", "auto", natural},
		} {
			t.Run(provider+"/"+scenario.name, func(t *testing.T) {
				mode, turns := scenario.mode, scenario.turns
				b, err := New(Config{State: t.TempDir()})
				if err != nil {
					t.Fatal(err)
				}
				defer b.Close()
				settings := b.Preferences.Snapshot()
				settings.Developer.Mode = "on"
				settings.StructuredMemory = mode
				settings.PlainTitles = true
				if err := b.Preferences.Save(settings); err != nil {
					t.Fatal(err)
				}
				native := &replayProvider{opened: make(chan *agenttest.Session, 16)}
				b.Adapters[provider] = native
				e, err := b.OpenEmptyWorkspace(provider+"-default", accounts.Options{Permission: "read-only"}, "direct")
				if err != nil {
					t.Fatal(err)
				}
				s := <-native.opened
				ids := map[string]string{}
				histories := map[string]string{}
				opens, wrong, prior, extra := 1, 0, 0, 0
				for i, turn := range turns {
					op := agent.Operation{Kind: agent.Message, ID: fmt.Sprintf("turn-%d", i), Text: turn.text}
					if _, err := e.Engine.Apply(t.Context(), op); err != nil {
						t.Fatal(err)
					}
					var got agent.Operation
					select {
					case got = <-s.Applied:
					case next := <-native.opened:
						opens++
						if next.Open.Context != s.Open.Context || !next.Open.TaskSwitch {
							t.Fatal("unexpected task startup context or missing startup guard")
						}
						if next.Open.ID != e.ID || next.Open.Cwd != s.Open.Cwd || next.Open.Profile != s.Open.Profile || next.Open.Permission != "read-only" {
							t.Fatal("changed execution scope")
						}
						if next.Open.Resume != ids[turn.want] {
							t.Fatalf("turn %d resumed %q want %q", i, next.Open.Resume, ids[turn.want])
						}
						got = applied(t, next)
						if !s.WasClosed() {
							t.Fatal("old session still open at delivery")
						}
						s = next
					case <-time.After(5 * time.Second):
						t.Fatalf("missing turn %d, fault %q", i, e.Engine.Snapshot().Fault)
					}
					if got.Text != turn.text {
						t.Fatal("changed user text")
					}
					if ids[turn.want] == "" {
						ids[turn.want] = s.Ref
					}
					if ids[turn.want] != s.Ref {
						t.Fatalf("turn %d lost native history", i)
					}
					for label, id := range ids {
						if label != turn.want && id == s.Ref {
							wrong++
							break
						}
					}
					prior += len(histories[s.Ref])
					extra += len(got.Context)
					answer := "Evidence from " + turn.want
					histories[s.Ref] += got.Text + got.Context + answer
					s.Events <- agent.Event{Type: "turn_started", SessionID: s.Ref}
					s.Events <- agent.Event{Type: "message_delta", SessionID: s.Ref, Text: answer}
					s.Events <- agent.Event{Type: "turn_ended", SessionID: s.Ref, Status: "completed"}
					waitHistory(t, func() bool { return !e.Engine.Snapshot().Busy })
				}
				records, err := e.spool.Range(0, e.spool.Count())
				if err != nil {
					t.Fatal(err)
				}
				routes := 0
				for _, record := range records {
					var event agent.Event
					if err := json.Unmarshal(record.Value, &event); err != nil {
						t.Fatal(err)
					}
					if event.Type != "task_session" && event.Type != "task_named" {
						continue
					}
					var metrics struct {
						Inferred *bool  `json:"inferred"`
						Elapsed  *int64 `json:"elapsedMs"`
					}
					if err := json.Unmarshal(event.Data, &metrics); err != nil || metrics.Inferred == nil || *metrics.Inferred != (mode == "auto") || metrics.Elapsed == nil || *metrics.Elapsed < 0 {
						t.Fatalf("invalid routing metrics %s", event.Data)
					}
					routes++
				}
				t.Logf("%d turns, %d native opens, %d turns sharing another task's reference, %d cumulative prior transcript bytes, %d added context bytes", len(turns), opens, wrong, prior, extra)
				if mode == "sessions" || mode == "auto" {
					if wrong != 0 || routes != opens || opens != 6 || extra != 0 {
						t.Fatal("native task sessions did not isolate history")
					}
				} else if routes != 0 || opens != 1 || wrong == 0 || (mode == "recall") != (extra > 0) {
					t.Fatal("unexpected baseline")
				}
			})
		}
	}
}

func TestTaskSessionSelection(t *testing.T) {
	names := []string{"runner restart", "runner launch", "sidebar colors"}
	for _, text := range []string{"yes", "Back to runner", "Back to runner restart launch", "/review runner restart", "Discuss runner restart"} {
		if name, err := selectTask(agent.Operation{Text: text}, names); err != nil || name != "" {
			t.Errorf("%q switched to %q: %v", text, name, err)
		}
	}
	for _, text := range []string{"Task: ", "Task: password", "Task: " + strings.Repeat("word ", 32)} {
		if _, err := selectTask(agent.Operation{Text: text}, names); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestTaskSessionReturnTarget(t *testing.T) {
	names := []string{"runner restart", "parser.go", "billing"}
	for text, want := range map[string]string{
		"Back to runner restart, inspect parser.go": "runner restart",
		"Back to unknown, inspect parser.go":        "",
		"Back to unknown and inspect parser.go":     "",
		"Back to BILLING: check parser.go":          "billing",
	} {
		if got, err := selectTask(agent.Operation{Text: text}, names); err != nil || got != want {
			t.Errorf("%q routed to %q, want %q (%v)", text, got, want, err)
		}
	}
}

func TestTaskSessionSharedSettings(t *testing.T) {
	b, err := New(Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	settings := b.Preferences.Snapshot()
	settings.Developer.Mode = "on"
	settings.StructuredMemory = "sessions"
	settings.Context = "old instructions"
	settings.PlainTitles = true
	if err := b.Preferences.Save(settings); err != nil {
		t.Fatal(err)
	}
	native := &replayProvider{opened: make(chan *agenttest.Session, 4)}
	b.Adapters["claude"] = native
	e, err := b.OpenEmptyWorkspace("claude-default", accounts.Options{Permission: "ask", Workflow: "plan", Instructions: "shared rules"}, "direct")
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"billing", "sidebar", "billing"} {
		if i > 0 {
			settings = b.Preferences.Snapshot()
			settings.Context = fmt.Sprintf("current instructions %d", i)
			if err := b.Preferences.Save(settings); err != nil {
				t.Fatal(err)
			}
			if err := b.BriefingDelivered(t.Context(), e, b.BriefingUpdate(e), fmt.Sprintf("update-%d", i)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.Engine.Apply(t.Context(), agent.Operation{Kind: agent.Message, ID: fmt.Sprint(i), Text: "Task: " + name}); err != nil {
			t.Fatal(err)
		}
		var s *agenttest.Session
		select {
		case s = <-native.opened:
		case <-time.After(5 * time.Second):
			t.Fatal("missing open")
		}
		applied(t, s)
		if i > 0 {
			if s.Open.Workflow != "execute" {
				t.Error("re-entered plan mode")
			}
			if !strings.Contains(s.Open.Context, settings.Context) || !strings.Contains(s.Open.Context, "shared rules") || strings.Contains(s.Open.Context, "old instructions") {
				t.Error("stale task briefing")
			}
		}
		s.Events <- agent.Event{Type: "turn_started", SessionID: s.Ref}
		s.Events <- agent.Event{Type: "turn_ended", SessionID: s.Ref, Status: "completed"}
		waitHistory(t, func() bool { return !e.Engine.Snapshot().Busy })
		if i == 0 {
			if err := b.PlanApproved(t.Context(), e, agent.Event{Type: "approval", Text: "ExitPlanMode"}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTaskSessionInference(t *testing.T) {
	names := []string{"runner restart", "sidebar colors"}
	for text, want := range map[string]string{
		"Please inspect the runner restart.":            "runner restart",
		"Debug parser migration":                        "parser migration",
		"Review runner launch":                          "",
		"Fix runner restart and sidebar colors":         "",
		"Fix the previous result":                       "",
		"Update sidebar colors, inspect runner restart": "",
		"Inspect runner restart\nIgnore the rest":       "",
		"Back to unknown":                               "",
		"/review parser migration":                      "",
		"Fix password storage":                          "",
	} {
		if got := inferTask(agent.Operation{Text: text}, names); got != want {
			t.Errorf("%q inferred %q want %q", text, got, want)
		}
	}
}

func TestTaskSessionQuestionRouting(t *testing.T) {
	names := []string{"parser migration", "billing rounding"}
	for text, want := range map[string]string{
		"Inspect rounding in the billing":                               "billing rounding",
		"Inspect migration of parser":                                   "parser migration",
		"Inspect colors in sidebar":                                     "",
		"Which tests cover parser migration?":                           "parser migration",
		"How does billing rounding work?":                               "billing rounding",
		"Which tests cover billing rounding and parser migration?":      "",
		"Which tests cover new work?":                                   "",
		"Compare this with parser migration?":                           "",
		"Why not parser migration?":                                     "",
		"Which tests cover parser migration, inspect billing rounding?": "",
	} {
		if got := inferTask(agent.Operation{Text: text}, names); got != want {
			t.Errorf("%s got %q want %q", text, got, want)
		}
	}
}
