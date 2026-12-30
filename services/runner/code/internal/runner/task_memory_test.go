package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
)

func TestStructuredMemoryDispatch(t *testing.T) {
	for _, provider := range []string{"codex", "claude"} {
		for _, mode := range []string{"", "shadow", "recall"} {
			t.Run(provider+"/"+mode, func(t *testing.T) {
				b, err := New(Config{State: t.TempDir()})
				if err != nil {
					t.Fatal(err)
				}
				defer b.Close()
				settings := b.Preferences.Snapshot()
				settings.Developer.Mode = "on"
				settings.StructuredMemory = mode
				if err := b.Preferences.Save(settings); err != nil {
					t.Fatal(err)
				}
				fake := &agenttest.Adapter{}
				b.Adapters[provider] = fake
				e, err := b.OpenEmptyWorkspace(provider+"-default", accounts.Options{}, "direct")
				if err != nil {
					t.Fatal(err)
				}
				submit := func(id, text string) {
					t.Helper()
					if _, err := e.Engine.Apply(t.Context(), agent.Operation{ID: id, Kind: agent.Message, Text: text, Context: "existing"}); err != nil {
						t.Fatal(err)
					}
				}
				finish := func(answer string) {
					fake.Session.Events <- agent.Event{Type: "turn_started"}
					fake.Session.Events <- agent.Event{Type: "message_delta", Text: answer}
					fake.Session.Events <- agent.Event{Type: "message_delta", AgentID: "child", Text: "private child"}
					fake.Session.Events <- agent.Event{Type: "turn_ended", Status: "completed"}
				}
				submit("a", "Investigate runner restart")
				_ = applied(t, fake.Session)
				finish("Inspect the host journal.")
				submit("b", "Update sidebar colors")
				_ = applied(t, fake.Session)
				submit("c", "Back to runner restart")
				finish("Blue icons.")
				op := applied(t, fake.Session)
				if op.Text != "Back to runner restart" || !strings.HasPrefix(op.Context, "existing") || (mode != "recall" && op.Context != "existing") {
					t.Fatalf("unexpected delivery %+v", op)
				}
				finish("Done")
				waitHistory(t, func() bool { return !e.Engine.Snapshot().Busy })
				// The sidebar answer is now a non-adjacent match. Turning
				// memory off must suppress both delivery and the journal entry.
				settings = b.Preferences.Snapshot()
				settings.Developer.Mode = "on"
				settings.StructuredMemory = "off"
				if err := b.Preferences.Save(settings); err != nil {
					t.Fatal(err)
				}
				submit("d", "Back to sidebar colors")
				if got := applied(t, fake.Session); got.Context != "existing" {
					t.Errorf("Off changed provider context: %q", got.Context)
				}
				finish("Finished")
				waitHistory(t, func() bool { return !e.Engine.Snapshot().Busy })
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
					if event.Type != "memory_route" {
						continue
					}
					routes++
					if event.OperationID != "c" || event.Status != "memory_"+mode || !strings.Contains(event.Text, "host journal") || strings.Contains(event.Text, "Blue icons") || strings.Contains(event.Text, "private child") {
						t.Fatalf("wrong route %+v", event)
					}
					if mode == "recall" && op.Context != "existing\n\n"+event.Text {
						t.Fatalf("packet differed from sent context %q", op.Context)
					}
				}
				if (mode == "" && routes != 0) || (mode != "" && routes != 1) {
					t.Fatalf("%d routes", routes)
				}
			})
		}
	}
}

func recallMode() (string, uint64) { return "recall", 0 }

func TestTaskMemorySelection(t *testing.T) {
	m := taskMemory{setting: recallMode}
	op := func(text string) agent.Operation { return agent.Operation{Text: text} }
	m.Complete(op("Runner crash on restart"), "first")
	m.Complete(op("Runner crash on launch"), "second")
	m.Complete(op("Sidebar icons"), "third")
	for _, q := range []string{"runner crash", "yes", "sidebar icons", "restart", "/runner crash restart", "runner crash restart password"} {
		if packet, _ := m.Recall(op(q)); packet != "" {
			t.Errorf("%q selected %s", q, packet)
		}
	}
	m.Complete(op("runner crash restart investigation"), "new answer")
	if len(m.slots) != 3 || m.slots[0].Goal != "Runner crash on restart" {
		t.Fatal(m.slots)
	}
	m.Complete(op("Look in src/sidebar.ts"), "inspect")
	m.Complete(op("Hidden credentials"), "never")
	m.Complete(op("Login errors"), "password = secret")
	if len(m.slots) != 4 {
		t.Fatal(m.slots)
	}
	if packet, _ := m.Recall(op("runner crash restart")); !strings.Contains(packet, "new answer") {
		t.Fatal(packet)
	}
	for i := range maxTaskSlots {
		m.Complete(op(fmt.Sprintf("file%d.go", i)), "ok")
	}
	if len(m.slots) != maxTaskSlots {
		t.Fatal(len(m.slots))
	}
	if packet, _ := m.Recall(op("file0.go")); packet == "" {
		t.Fatal("missing exact file match")
	}
	if packet, _ := m.Recall(op("src/sidebar.ts")); packet != "" {
		t.Fatal("evicted slot reused")
	}
}

func TestTaskMemoryScope(t *testing.T) {
	for _, e := range []*Execution{{Purpose: agent.Help, Profile: accounts.Profile{Provider: "claude"}}, {Purpose: agent.Coding, Profile: accounts.Profile{Provider: "acp"}}} {
		if newTaskMemory(recallMode, e) != nil {
			t.Fatal("unexpected memory")
		}
	}
}

func BenchmarkTaskMemoryRecall(b *testing.B) {
	m := taskMemory{setting: recallMode}
	for i := range maxTaskSlots {
		m.Complete(agent.Operation{Text: fmt.Sprintf("Investigate file%d.go", i)}, "The handler needs a regression test.")
	}
	op := agent.Operation{Text: "Back to file0.go, check the handler again"}
	for b.Loop() {
		if packet, _ := m.Recall(op); packet == "" {
			b.Fatal("expected match")
		}
	}
}

func TestTaskMemoryAnswerBound(t *testing.T) {
	m := taskMemory{setting: recallMode}
	// The last 512 bytes start inside the euro sign.
	want := strings.Repeat("x ", 255)
	m.Complete(agent.Operation{Text: "Runner restart"}, "Earlier text €"+want)
	if len(m.slots) != 1 || m.slots[0].Answer != want {
		t.Fatal("expected only the complete UTF-8 suffix within 512 bytes")
	}
}

func TestTaskMemoryLivePreferences(t *testing.T) {
	b, err := New(Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	set := func(mode string) {
		t.Helper()
		s := b.Preferences.Snapshot()
		s.Developer.Mode = "on"
		s.StructuredMemory = mode
		if err := b.Preferences.Save(s); err != nil {
			t.Fatal(err)
		}
	}
	m := newTaskMemory(b.Preferences.StructuredMemory, &Execution{Purpose: agent.Coding, Profile: accounts.Profile{Provider: "codex"}})
	a := agent.Operation{Text: "Runner restart"}
	bTask := agent.Operation{Text: "Sidebar colors"}
	m.Recall(a)
	set("recall")
	m.Complete(a, "Started while off")
	m.Recall(bTask)
	m.Complete(bTask, "Blue")
	if packet, _ := m.Recall(a); packet != "" {
		t.Fatal("indexed a request begun while off")
	}
	m.Complete(a, "Inspect journal")
	set("shadow")
	if packet, shadow := m.Recall(bTask); packet == "" || !shadow {
		t.Fatal("preview mode did not take effect")
	}
	set("off")
	set("recall")
	if packet, _ := m.Recall(bTask); packet != "" {
		t.Fatal("retained memory across Off")
	}
}

func TestTaskMemoryFollowupsPreserveSubjects(t *testing.T) {
	m := taskMemory{setting: recallMode}
	op := func(text string) agent.Operation { return agent.Operation{Text: text} }
	m.Complete(op("Inspect runner restart"), "journal")
	m.Complete(op("Inspect runner shutdown"), "exit")
	m.Complete(op("Update sidebar colors"), "theme")
	for _, text := range []string{"Yes, continue.", "Compare this with runner restart, but stay here."} {
		if packet, _ := m.Recall(op(text)); packet != "" {
			t.Errorf("unexpected recall for %q", text)
		}
		m.Complete(op(text), "follow-up")
	}
	if len(m.slots) != 3 {
		t.Errorf("retained %d distinct subjects", len(m.slots))
	}
	if packet, _ := m.Recall(op("Which tests cover runner restart?")); !strings.Contains(packet, "journal") {
		t.Errorf("lost earlier decision: %s", packet)
	}
}
