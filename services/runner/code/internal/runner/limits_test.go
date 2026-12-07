package runner

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/accounts"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent/agenttest"
)

type admissionFixture struct{ entered, release chan struct{} }

func (a *admissionFixture) Open(ctx context.Context, options agent.Open) (agent.Session, error) {
	close(a.entered)
	select {
	case <-a.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return (&agenttest.Adapter{}).Open(ctx, options)
}

func TestAgentAdmissionReservesPendingStartsAndReleasesConfirmedExit(t *testing.T) {
	b, err := New(Config{State: t.TempDir(), MaxLiveAgents: 1, MaxLiveCommands: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	a := &admissionFixture{make(chan struct{}), make(chan struct{})}
	b.Adapters["codex"] = a
	started := make(chan *Execution, 1)
	failed := make(chan error, 1)
	go func() {
		e, err := b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct")
		started <- e
		failed <- err
	}()
	select {
	case <-a.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("startup did not enter adapter")
	}
	_, second := b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct")
	close(a.release)
	if second == nil || !strings.Contains(second.Error(), "capacity") {
		t.Fatalf("pending start did not reserve capacity: %v", second)
	}
	if !strings.Contains(second.Error(), "0 live, 1 starting; limit 1") {
		t.Fatalf("admission did not explain the reserved capacity: %v", second)
	}
	e := <-started
	if err = <-failed; err != nil {
		t.Fatal(err)
	}
	if _, err = b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct"); err == nil || !strings.Contains(err.Error(), "1 live, 0 starting; limit 1") {
		t.Fatalf("live execution limit was not explained: %v", err)
	}
	if err = e.Engine.Close(); err != nil {
		t.Fatal(err)
	}
	b.Adapters["codex"] = &agenttest.Adapter{}
	if _, err = b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct"); err != nil {
		t.Fatalf("confirmed exit did not release admission: %v", err)
	}
}

func TestAgentAdmissionFailureReleasesReservationAndZeroIsBounded(t *testing.T) {
	b, err := New(Config{State: t.TempDir(), MaxLiveAgents: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err = b.OpenEmptyWorkspace("missing-profile", accounts.Options{}, "direct"); err == nil {
		t.Fatal("missing profile accepted")
	}
	b.Adapters["codex"] = &agenttest.Adapter{}
	if _, err = b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct"); err != nil {
		t.Fatal("failed admission leaked reservation", err)
	}
	defaultBench, err := New(Config{State: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer defaultBench.Close()
	if defaultBench.Config.MaxLiveAgents != 32 || defaultBench.Config.MaxLiveCommands != 128 {
		t.Fatal("zero became unlimited")
	}
	for _, cfg := range []Config{{State: t.TempDir(), MaxLiveAgents: -1}, {State: t.TempDir(), MaxLiveCommands: -1}} {
		if _, err = New(cfg); err == nil {
			t.Fatal("negative limit accepted")
		}
	}
}
