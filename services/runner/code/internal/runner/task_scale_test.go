package runner

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Each conversation fits the 32-name limit. The task label is ground truth,
// independent of the words the router sees. Similar subjects, paraphrases,
// and mentions of other work deliberately challenge the lexical rules.
var scaleSubjects = [][]string{
	{
		"runner restart", "sidebar colors", "parser migration", "cache eviction", "session cleanup",
		"runner shutdown", "editor shortcuts", "database rollback", "login redirect", "gateway timeout",
		"cache invalidation", "terminal resize", "journal recovery", "search ranking", "upload cancellation",
		"login retry", "browser permissions", "mobile layout", "webhook delivery", "query pagination",
		"terminal selection", "attachment thumbnails", "billing rounding", "branch deletion", "keyboard navigation",
		"journal rotation", "artifact export", "deployment health", "scheduler fairness", "unicode normalization",
	},
	{
		"worker crash", "queue ordering", "repository discovery", "window placement", "command history",
		"worker startup", "proxy headers", "schema validation", "plugin loading", "trace sampling",
		"queue cancellation", "markdown rendering", "approval expiry", "profile switching", "comment threading",
		"plugin discovery", "review notifications", "file indexing", "error reporting", "process isolation",
		"profile defaults", "draft persistence", "model pricing", "connection retries", "release packaging",
		"review templates", "blob storage", "tool routing", "theme contrast", "buffer overflow",
	},
}

type scaleTurn struct {
	task, text string
	revisit    bool
}

func scaleTurns(subjects []string, oldestFirst bool) []scaleTurn {
	var turns []scaleTurn
	for i, subject := range subjects {
		verb := []string{"Investigate", "Update", "Review", "Debug", "Inspect"}[i%5]
		turns = append(turns, scaleTurn{subject, verb + " " + subject, false})
		follow := "Yes, continue."
		if i%5 == 4 {
			follow = "Compare this with " + subjects[i-2] + ", but stay on this task."
		}
		turns = append(turns, scaleTurn{subject, follow, false})
	}
	// The first task returns after 58 intervening messages.
	// Also revisit in alternating oldest/newest order to separate the
	// effect of distance from the quality of a particular request.
	for pos := range subjects {
		i := pos
		if !oldestFirst {
			i = pos / 2
			if pos%2 == 1 {
				i = len(subjects) - 1 - i
			}
		}
		subject := subjects[i]
		text := "Inspect " + subject
		switch i % 4 {
		case 1:
			text = "Back to " + subject + ", what did we decide?"
		case 2:
			text = "Which tests cover " + subject + "?"
		case 3:
			words := strings.Fields(subject)
			text = "Review " + words[1] + " in the " + words[0]
		}
		turns = append(turns, scaleTurn{subject, text, true})
	}
	return turns
}

type scaleMetrics struct {
	turns, opens, crossTask, returns, lost int
	matches, wrong, hits, injected, prior  int
}

// Replay only successful, idle dispatches. As in TestTaskSessionReplay,
// each native history retains prompts, added context and fixed replies.
// This measures simulated transcript bytes, never tokens or model quality.
func (m *scaleMetrics) replay(t *testing.T, mode string, labelled, oldestFirst bool, subjects []string) {
	t.Helper()
	mem := taskMemory{setting: func() (string, uint64) { return mode, 1 }}
	var names []string
	var active string
	owners := map[string]string{}
	mixed := map[string]bool{}
	original := map[string]string{}
	history := map[string]int{}
	sources := map[string]string{}
	m.opens++
	for i, turn := range scaleTurns(subjects, oldestFirst) {
		m.turns++
		op := agent.Operation{ID: fmt.Sprint(i), Kind: agent.Message, Text: turn.text}
		if labelled && (i >= len(subjects)*2 || i%2 == 0) {
			op.Text = "Task: " + turn.task + "\n" + turn.text
		}
		if mode == "sessions" || mode == "auto" {
			name, err := selectTask(op, names)
			if err != nil {
				t.Fatal(err)
			}
			if name == "" && mode == "auto" {
				name = inferTask(op, names)
			}
			if name != "" && name != active {
				if active != "" {
					m.opens++
				}
				if !slices.Contains(names, name) {
					names = append(names, name)
				}
				if len(names) > maxTaskSlots {
					t.Fatal("fixture exceeds native session limit")
				}
				active = name
			}
		}
		// A collision and a lost history are separate errors: two tasks can
		// share a history even when both return to their original reference.
		if owner, ok := owners[active]; !ok {
			owners[active] = turn.task
		} else if owner != turn.task || mixed[active] {
			mixed[active] = true
			m.crossTask++
		}
		if turn.revisit {
			m.returns++
			if original[turn.task] != active {
				m.lost++
			}
		} else if _, ok := original[turn.task]; !ok {
			original[turn.task] = active
		}
		packet, preview := mem.Recall(op)
		if packet != "" {
			_, data, ok := strings.Cut(packet, "\n")
			var slot taskSlot
			if !ok || json.Unmarshal([]byte(data), &slot) != nil || sources[slot.Source] == "" {
				t.Fatalf("untraceable recall on turn %d", i)
			}
			m.matches++
			if sources[slot.Source] != turn.task {
				m.wrong++
			} else if turn.revisit {
				m.hits++
			}
			if !preview {
				op.Context = packet
			}
		}
		m.injected += len(op.Context)
		m.prior += history[active]
		answer := "Decision recorded for " + turn.task + "."
		history[active] += len(op.Text) + len(op.Context) + len(answer)
		sources[op.ID] = turn.task
		mem.Complete(op, answer)
	}
}

func TestTaskSessionScale(t *testing.T) {
	t.Run("mixed", func(t *testing.T) { compareScale(t, false) })
	t.Run("oldest-first", func(t *testing.T) { compareScale(t, true) })
}

func compareScale(t *testing.T, oldestFirst bool) {
	t.Helper()
	var baseline, shadow scaleMetrics
	for _, mode := range []string{"off", "shadow", "recall", "sessions", "auto", "labelled"} {
		var m scaleMetrics
		for _, subjects := range scaleSubjects {
			router := mode
			if mode == "labelled" {
				router = "sessions"
			}
			m.replay(t, router, mode == "labelled", oldestFirst, subjects)
		}
		t.Logf("%s turns=%d opens=%d turns seeing another task=%d missed original histories=%d/%d recall hits on returns=%d wrong matches=%d/%d added bytes=%d cumulative prior bytes=%d", mode, m.turns, m.opens, m.crossTask, m.lost, m.returns, m.hits, m.wrong, m.matches, m.injected, m.prior)
		if m.turns != 180 || m.returns != 60 || (mode != "recall" && m.injected != 0) {
			t.Fatal("invalid workload or unexpected context injection")
		}
		switch mode {
		case "off":
			baseline = m
			if m.opens != 2 || m.matches != 0 || m.lost != 0 {
				t.Fatal("invalid single-history control")
			}
		case "shadow":
			shadow = m
			if m.prior != baseline.prior || (m.hits != m.returns || m.wrong != 0) || m.opens != baseline.opens {
				t.Fatal("preview changed history, missed a known return or matched another task")
			}
		case "recall":
			if (m.injected > 0) != (shadow.matches > 0) || m.prior < baseline.prior ||
				m.matches != shadow.matches || m.wrong != shadow.wrong || m.hits != shadow.hits {
				t.Fatal("recall diverged from preview")
			}
		case "sessions":
			if m != baseline {
				t.Fatal("manual mode switched without a named session")
			}
		case "auto":
			if m.opens <= baseline.opens || m.crossTask >= baseline.crossTask || m.prior >= baseline.prior {
				t.Fatal("inference failed to separate tasks")
			}
		case "labelled":
			if m.opens != 120 || m.crossTask != 0 || m.lost != 0 {
				t.Fatal("explicit task names failed to preserve the 60 histories")
			}
		}
	}
}
