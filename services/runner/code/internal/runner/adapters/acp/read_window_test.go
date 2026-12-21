package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/adapters/jsonl"
)

func readRequest(id int) jsonl.Message {
	return jsonl.Message{Method: "fs/read_text_file", ID: json.RawMessage(fmt.Sprint(id))}
}

func TestReadWindow(t *testing.T) {
	for _, method := range []string{"fs/write_text_file", "_lazybox/write_text_file", "_lazybox/lookup_write", "session/request_permission", ""} {
		t.Run("barrier_"+method, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var w readWindow
				entered := make(chan string, 10)
				release := make(chan struct{})
				defer close(release)
				finished := make(chan struct{})
				go func() {
					defer close(finished)
					for i := range 9 {
						w.dispatch(ctx, readRequest(i), func(m jsonl.Message) {
							entered <- string(m.ID)
							<-release
						})
					}
					w.dispatch(ctx, jsonl.Message{ID: json.RawMessage("9"), Method: method}, func(jsonl.Message) { entered <- "barrier" })
				}()
				synctest.Wait()
				if len(entered) != 8 {
					t.Fatalf("wanted eight concurrent reads, got %d", len(entered))
				}
				for range 8 {
					<-entered
				}
				release <- struct{}{}
				synctest.Wait()
				if len(entered) != 1 || <-entered != "8" {
					t.Fatal("ninth read did not wait for one slot, or barrier passed early")
				}
				for range 8 {
					release <- struct{}{}
				}
				<-finished
				if <-entered != "barrier" {
					t.Fatal("lost ordered request")
				}
			})
		})
	}
}

func TestReadWindowCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var w readWindow
		release := make(chan struct{})
		defer close(release)
		finished := make(chan bool, 1)
		go func() {
			for i := range 8 {
				w.dispatch(ctx, readRequest(i), func(jsonl.Message) { <-release })
			}
			finished <- w.dispatch(ctx, readRequest(8), func(jsonl.Message) { t.Error("started a canceled read") })
		}()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case ok := <-finished:
			if ok {
				t.Fatal("accepted read after cancellation")
			}
		default:
			t.Fatal("saturated queue blocked cancellation")
		}
	})
}

func TestReadWindowWireOrder(t *testing.T) {
	s := open(t, agent.Open{Permission: "yolo"})
	if got := text(say(t, s, "read-burst")); got != "hello readme|# Fixture|-32002|after" {
		t.Fatal(got)
	}
}

func TestReadInterruptIsTurnScoped(t *testing.T) {
	s := open(t, agent.Open{Permission: "ask"}).(*session)
	if _, err := s.Apply(t.Context(), agent.Operation{ID: "wait", Kind: agent.Message, Text: "wait"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, typed("message_delta"))
	s.mu.Lock()
	readCtx := s.readContextLocked()
	s.mu.Unlock()
	if _, err := s.Apply(t.Context(), agent.Operation{ID: "stop", Kind: agent.Interrupt}); err != nil {
		t.Fatal(err)
	}
	if readCtx.Err() != context.Canceled {
		t.Fatal("interruption did not cancel file reads")
	}
	until(t, s, typed("turn_ended"))
	if got := text(say(t, s, "read:"+filepath.Join(s.cwd, "README.md"))); got != "content=# Fixture\nhello readme\n" {
		t.Fatal(got)
	}
}

func TestFileReadLongLines(t *testing.T) {
	s := &session{cwd: t.TempDir(), ctx: t.Context()}
	path := filepath.Join(s.cwd, "lines.txt")
	large := strings.Repeat("x", 16384)
	if err := os.WriteFile(path, []byte(large+"\n"+large+"end\nlast"), 0600); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{large + "\n", large + "end\n", "last", ""} {
		raw, _ := json.Marshal(map[string]any{"path": path, "line": i + 1, "limit": 1})
		got, err := s.readFile(raw)
		if err != nil || got.(map[string]string)["content"] != want {
			t.Fatalf("line %d: wrong range or error %v", i+1, err)
		}
	}
}

func BenchmarkReadWindow(b *testing.B) {
	for _, latency := range []time.Duration{0, time.Millisecond} {
		for _, width := range []int{1, 8} {
			b.Run(fmt.Sprintf("delay=%s/slots=%d", latency, width), func(b *testing.B) {
				dir := b.TempDir()
				s := &session{cwd: dir, ctx: b.Context()}
				path := filepath.Join(dir, "input")
				req := readRequest(0)
				req.Params, _ = json.Marshal(map[string]string{"path": path})
				if err := os.WriteFile(path, []byte("benchmark"), 0600); err != nil {
					b.Fatal(err)
				}
				work := func(m jsonl.Message) {
					time.Sleep(latency) // simulated storage delay per read
					if _, err := s.readFile(m.Params); err != nil {
						b.Error(err)
					}
				}
				w := readWindow{done: make(chan struct{}, width)}
				for b.Loop() {
					for range 8 {
						w.dispatch(b.Context(), req, work)
					}
					w.dispatch(b.Context(), jsonl.Message{}, func(jsonl.Message) {})
				}
			})
		}
	}
}
