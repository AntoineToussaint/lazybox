package runner

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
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
	e := <-started
	if err = <-failed; err != nil {
		t.Fatal(err)
	}
	if _, err = b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct"); err == nil {
		t.Fatal("live execution exceeded configured limit")
	}
	if err = e.Engine.Close(); err != nil {
		t.Fatal(err)
	}
	b.Adapters["codex"] = &agenttest.Adapter{}
	if _, err = b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct"); err != nil {
		t.Fatalf("confirmed exit did not release admission: %v", err)
	}
}

func TestAgentAdmissionFailureReleasesReservationAndDefaultIsUncapped(t *testing.T) {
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
	if defaultBench.Config.MaxLiveAgents != 0 || defaultBench.Config.MaxLiveCommands != 128 {
		t.Fatal("unexpected default limits")
	}
	for _, cfg := range []Config{{State: t.TempDir(), MaxLiveAgents: -1}, {State: t.TempDir(), MaxLiveCommands: -1}} {
		if _, err = New(cfg); err == nil {
			t.Fatal("negative limit accepted")
		}
	}
}

type admissionMemory struct {
	systemMemory
	critical atomic.Bool
	sampled  chan struct{}
}

func (m *admissionMemory) Critical() (bool, error) {
	v := m.critical.Load()
	select {
	case m.sampled <- struct{}{}:
	default:
	}
	return v, nil
}

func TestAgentAdmissionPressure(t *testing.T) {
	for _, action := range []string{"recover", "cancel", "shutdown", "timeout"} {
		t.Run(action, func(t *testing.T) {
			b := freshBench(t)
			m := &admissionMemory{sampled: make(chan struct{}, 1)}
			m.critical.Store(true)
			b.Config.CommandMemory = m
			b.admission.retry = time.Millisecond * 5
			if action == "timeout" {
				b.admission.wait = 50 * time.Millisecond
			}
			b.Adapters["codex"] = &agenttest.Adapter{}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go func() {
				_, err := b.OpenEmptyWorkspaceContext(ctx, "codex-default", accounts.Options{}, "direct")
				result <- err
			}()
			select {
			case <-m.sampled:
			case <-time.After(time.Second):
				t.Fatal("missing probe")
			}
			var want error
			switch action {
			case "recover":
				m.critical.Store(false)
			case "cancel":
				cancel()
				want = context.Canceled
			case "shutdown":
				b.Close()
				want = errRunnerStopping
			case "timeout":
				want = errAgentMemory
			}
			if err := <-result; !errors.Is(err, want) {
				t.Fatalf("got %v want %v", err, want)
			}
			if len(b.pending) != 0 || (len(b.List()) == 1) != (want == nil) {
				t.Fatal("unexpected reservation or execution")
			}
		})
	}
}

func TestAgentAdmissionBeyond32(t *testing.T) {
	b := freshBench(t)
	b.Adapters["codex"] = &agenttest.Adapter{}
	for i := 0; i < 33; i++ {
		if _, err := b.OpenEmptyWorkspace("codex-default", accounts.Options{}, "direct"); err != nil {
			t.Fatalf("start %d: %v", i+1, err)
		}
	}
}
