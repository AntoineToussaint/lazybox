package telemetry

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestLatestModelExcludesChildrenAndOrdersReports(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	sc := Scope{Execution: "exec", Conversation: "conv", Profile: "account", Provider: "claude"}
	for _, r := range []Record{{ID: "old", Scope: sc, Agent: "root", Model: "old", ObservedAt: time.Now().Add(-time.Minute)}, {ID: "new", Scope: sc, Agent: "root", Model: "new", ObservedAt: time.Now()}, {ID: "child", Scope: sc, Agent: "child", Model: "child", ObservedAt: time.Now().Add(time.Minute)}} {
		if err = s.Put(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	model, err := s.LatestModel(ctx, "exec")
	if err != nil || model != "new" {
		t.Fatal(model, err)
	}
	if model, err = s.LatestModel(ctx, "absent"); err != nil || model != "" {
		t.Fatal(model, err)
	}
}

// The latest model is read on every session view: it is answered from memory
// until a write for that conversation, and reports never queue behind a
// write under way.
func TestLatestModelFollowsWritesAndNeverWaitsForOne(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	sc := Scope{Execution: "exec", Conversation: "conv", Profile: "account", Provider: "claude"}
	if err = s.Put(ctx, Record{ID: "first", Scope: sc, Agent: "root", Model: "sonnet", ObservedAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if model, err := s.LatestModel(ctx, "exec"); err != nil || model != "sonnet" {
		t.Fatal(model, err)
	}
	if err = s.PutContext(ctx, ContextSnapshot{Scope: sc, Agent: "root", Model: "opus"}); err != nil {
		t.Fatal(err)
	}
	if model, err := s.LatestModel(ctx, "exec"); err != nil || model != "opus" {
		t.Fatalf("a remembered model outlived a newer report: %q %v", model, err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE baselines SET body=body`); err != nil {
		t.Fatal(err)
	}
	read, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if model, err := s.LatestModel(read, "exec"); err != nil || model != "opus" {
		t.Fatalf("the latest model waited for a write under way: %q %v", model, err)
	}
	if _, err = s.Report(read, Query{Execution: "exec"}); err != nil {
		t.Fatalf("a report waited for a write under way: %v", err)
	}
}

func TestCommandRunsAreRecordedPerExecution(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = s.PutCommand(ctx, CommandRun{ID: "orphan"}); err == nil {
		t.Fatal("a run without its execution is unattributable")
	}
	sc := Scope{Workspace: "ws", Conversation: "conv", Execution: "exec"}
	for _, c := range []CommandRun{{ID: "a", Scope: sc, Filter: "go-test", ExitCode: 1, OutputBytes: 1 << 20, AgentBytes: 2048}, {ID: "b", Scope: sc, Filter: "passthrough", OutputBytes: 10, AgentBytes: 60}, {ID: "a", Scope: sc, Filter: "go-test", ExitCode: 1, OutputBytes: 1 << 20, AgentBytes: 1024}} {
		if err = s.PutCommand(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	runs, err := s.Commands(ctx, "exec")
	if err != nil || len(runs) != 2 || runs[0].ID != "a" || runs[0].AgentBytes != 1024 || runs[0].Filter != "go-test" || runs[0].ExitCode != 1 || runs[0].Scope != sc || runs[0].ObservedAt.IsZero() || runs[1].ID != "b" {
		t.Fatalf("%v %+v", err, runs)
	}
	if runs, err = s.Commands(ctx, "absent"); err != nil || len(runs) != 0 {
		t.Fatal(runs, err)
	}
}
