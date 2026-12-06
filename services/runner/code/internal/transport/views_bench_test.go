package transport

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// What every window asks each few seconds, with fifty conversations open:
// Info (every live conversation's view) and a page of History.
func BenchmarkViewsOfFiftyConversations(b *testing.B) {
	b.Setenv("TEST_PROFILE_A", "credential-a")
	root := b.TempDir()
	bench, err := runner.New(runner.Config{State: root, MaxLiveAgents: 64, Profiles: []accounts.Profile{{ID: "a", Provider: "codex", Isolation: "environment", Home: filepath.Join(root, "a"), EnvRefs: map[string]string{"OPENAI_API_KEY": "TEST_PROFILE_A"}}}})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = bench.Close() })
	bench.Adapters["codex"] = &agenttest.Adapter{}
	for range 50 {
		if _, err := bench.Open("a", b.TempDir(), "", accounts.Options{}, "direct", "", ""); err != nil {
			b.Fatal(err)
		}
	}
	s := &Service{Bench: bench}
	ctx := context.Background()
	b.Run("Info", func(b *testing.B) {
		for range b.N {
			if info, err := s.Info(ctx, &pb.InfoRequest{}); err != nil || len(info.Sessions) != 50 {
				b.Fatal(len(info.GetSessions()), err)
			}
		}
	})
	b.Run("ListHistory", func(b *testing.B) {
		for range b.N {
			if page, err := s.ListHistory(ctx, &pb.ListHistoryRequest{Limit: 50}); err != nil || len(page.Sessions) != 50 {
				b.Fatal(len(page.GetSessions()), err)
			}
		}
	})
}
