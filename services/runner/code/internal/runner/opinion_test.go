package runner

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

type opinionStub func(context.Context, agent.Open, string, func(string) error) error

func (f opinionStub) SecondOpinion(ctx context.Context, o agent.Open, prompt string, emit func(string) error, _ func(agent.Event) error) error {
	return f(ctx, o, prompt, emit)
}

func TestSecondOpinion(t *testing.T) {
	b := &Bench{}
	for _, in := range [][2]string{{" ", "x"}, {strings.Repeat("a", 1001), ""}, {"question", strings.Repeat("b", 2001)}} {
		if err := b.SecondOpinion(t.Context(), "session", "account", "", in[0], in[1], nil); err == nil || !strings.Contains(err.Error(), "characters") {
			t.Fatalf("limits: %v", err)
		}
	}
	var previous string
	for _, q := range []string{"first", "second"} {
		var got string
		err := runOpinion(t.Context(), opinionStub(func(ctx context.Context, o agent.Open, prompt string, emit func(string) error) error {
			if prompt != `{"excerpt":"selected","question":"`+q+`"}` || o.Cwd == previous || o.Resume != "" || o.Tools != nil {
				t.Fatal("unexpected context")
			}
			entries, err := os.ReadDir(o.Cwd)
			if err != nil || len(entries) > 0 {
				t.Fatal("not an empty directory")
			}
			previous = o.Cwd
			if _, ok := ctx.Deadline(); !ok {
				t.Fatal("no deadline")
			}
			if err := emit("one"); err != nil {
				return err
			}
			return emit(" two")
		}), agent.Open{}, q, "selected", func(s string) error { got += s; return nil }, nil)
		if err != nil || got != "one two" {
			t.Fatalf("%q %v", got, err)
		}
		if _, err := os.Stat(previous); !os.IsNotExist(err) {
			t.Fatal("temporary folder retained")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := runOpinion(ctx, opinionStub(func(ctx context.Context, _ agent.Open, _ string, emit func(string) error) error {
		cancel()
		return emit("late")
	}), agent.Open{}, "q", "", func(string) error { t.Fatal("late text"); return nil }, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
