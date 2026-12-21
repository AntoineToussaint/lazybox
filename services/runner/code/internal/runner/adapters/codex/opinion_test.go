package codex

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
	binary := filepath.Join(t.TempDir(), "codex")
	const server = `#!/bin/sh
while IFS= read -r line; do
 id=$(printf '%s' "$line" | sed -n 's/.*"id":"\(lazybox-[0-9]*\)".*/\1/p')
 case "$line" in
 *'"method":"initialize"'*) printf '{"id":"%s","result":{}}\n' "$id";;
 *'"method":"config/read"'*) printf '{"id":"%s","result":{"config":{"mcp_servers":{"private":{}}}}}\n' "$id";;
 *'"method":"thread/start"'*'"features.shell_tool":false'*'"mcp_servers.private.enabled":false'*'"project_doc_max_bytes":0'*'"ephemeral":true'*'"sandbox":"read-only"'*) printf '{"id":"%s","result":{"thread":{"id":"fresh"}}}\n' "$id";;
 *'"method":"turn/start"'*'"text":"excerpt"'*)
 printf '{"id":"%s","result":{}}\n' "$id"
 printf '%s\n' '{"method":"item/agentMessage/delta","params":{"threadId":"previous","delta":"leak"}}' '{"method":"item/agentMessage/delta","params":{"threadId":"fresh","delta":"ok"}}' '{"method":"item/completed","params":{"threadId":"fresh","item":{"type":"agentMessage","text":"ok"}}}' '{"method":"turn/completed","params":{"threadId":"fresh","turn":{"status":"completed"}}}';;
 *'"id":"lazybox-'*) exit 1;;
 esac
done
`
	if err := os.WriteFile(binary, []byte(server), 0700); err != nil {
		t.Fatal(err)
	}
	var got string
	err := (Adapter{Binary: binary}).SecondOpinion(ctx, agent.Open{Cwd: t.TempDir(), Env: os.Environ()}, "excerpt", func(text string) error { got += text; return nil }, nil)
	if err != nil || got != "ok" {
		t.Fatalf("%q %v", got, err)
	}
}
