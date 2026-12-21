package claude

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

func TestSecondOpinion(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	worker := filepath.Join(t.TempDir(), "worker")
	const script = `read -r line
case "$line" in *'"method":"second_opinion"'*'"prompt":"selected"'*) ;; *) exit 1;; esac
id=$(printf '%s' "$line" | sed -n 's/.*"id":"\(lazybox-[0-9]*\)".*/\1/p')
printf '%s\n' '{"method":"opinion_delta","params":"ok"}' '{"method":"opinion_usage","params":{"requestId":"a"}}'
printf '{"id":"%s","result":{}}\n' "$id"
read -r line
`
	if err := os.WriteFile(worker, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	var got string
	err := (Adapter{Node: "sh", Worker: worker}).SecondOpinion(ctx, agent.Open{Cwd: t.TempDir(), Env: os.Environ()}, "selected", func(text string) error { got += text; return nil }, func(ev agent.Event) error { got += ev.Type; return nil })
	if err != nil || got != "okusage" {
		t.Fatalf("%q %v", got, err)
	}
}
