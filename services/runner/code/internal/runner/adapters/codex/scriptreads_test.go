package codex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/engine"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/journal"
)

// noFiles is the filesystem of a test that names none.
func noFiles(string) bool { return false }

// tree is a filesystem holding files, and remembers what it was asked.
type tree struct {
	files []string
	asked []string
}

func (t *tree) isFile(path string) bool {
	t.asked = append(t.asked, path)
	return slices.Contains(t.files, path)
}

// The scripts are Codex's, as recorded (codex-cli 0.177.4) or cut from them:
// each was reported as one unknown action, with no file.
func TestAScriptStatesTheFilesItsReadingCommandsName(t *testing.T) {
	const dir = "/w"
	files := []string{"/w/README.md", "/w/docs/README.md", "/w/docs/a.md", "/w/docs/b.md", "/w/api/tools.go", "/w/api/codex.go", "/w/link.md", "/w/40", "/outside/README.md"}
	for _, tc := range []struct {
		name, script string
		want         []string
	}{
		{"a read beside commands Codex does not summarise", `pwd; ls -a ..; cat README.md; rg --files -g 'AGENTS*.md'`, []string{"/w/README.md"}},
		{"the same read alone", `cat README.md`, []string{"/w/README.md"}},
		{"numbered and cut to a range", `nl -ba api/tools.go | sed -n '84,184p'; nl -ba api/codex.go | sed -n '1180,1204p'; sed -n '83,123p' docs/a.md; git --no-optional-locks status --porcelain`, []string{"/w/api/tools.go", "/w/api/codex.go", "/w/docs/a.md"}},
		{"several ranges of one file", `sed -n '650,665p;1279,1321p;1410,1424p' api/tools.go`, []string{"/w/api/tools.go"}},
		{"braces", `head -40 docs/{a,b}.md`, []string{"/w/docs/a.md", "/w/docs/b.md"}},
		{"quoted", `cat "docs/a.md" 'docs/b.md'`, []string{"/w/docs/a.md", "/w/docs/b.md"}},
		{"an option's value is no file, unless it is one", `head -n 40 docs/a.md; tail -n 99 docs/b.md`, []string{"/w/40", "/w/docs/a.md", "/w/docs/b.md"}},
		{"a link to a file, as the command sees it", `cat link.md`, []string{"/w/link.md"}},
		{"redirected", `cat docs/a.md > docs/new.md`, []string{"/w/docs/a.md"}},

		{"after a cd", `cd docs && cat README.md a.md`, []string{"/w/docs/README.md", "/w/docs/a.md"}},
		{"after a cd and back", `cd docs; head -5 a.md; cd ..; cat README.md`, []string{"/w/docs/a.md", "/w/README.md"}},
		{"a cd in a subshell stays there", `(cd docs && cat a.md); cat README.md`, []string{"/w/docs/a.md", "/w/README.md"}},
		{"a cd in a pipe stays there", `cd docs | cat; cat README.md`, []string{"/w/README.md"}},
		{"a cd in the background stays there", `cd docs & cat README.md`, []string{"/w/README.md"}},
		{"an absolute name after a move that cannot be followed", `cd "$D"; cat README.md /w/docs/a.md`, []string{"/w/docs/a.md"}},

		{"a search names no file", `rg -n 'grants|ready' docs/a.md`, nil},
		{"the same search beside another command", `pwd; rg -n 'grants|ready' docs/a.md; grep -n x docs/b.md`, nil},
		{"a listing names no file", `ls docs/a.md README.md`, nil},
		{"commands that may change a file", `rm docs/a.md; git mv docs/a.md docs/c.md; gofmt -w api/tools.go; sed -i 's/a/b/' docs/b.md; touch README.md`, nil},
		{"sed that does more than print", `sed -n '1,5p' -i docs/a.md; sed -n '/x/w docs/b.md' docs/a.md; sed 5q docs/a.md`, nil},
		{"a reader behind another command", `sudo cat README.md; xargs cat README.md; time cat README.md`, nil},
		{"where the shell stands is unknown: a variable", `cd "$D"; cat README.md`, nil},
		{"where the shell stands is unknown: cd alone, or back", `cd; cat README.md; cd -; cat README.md`, nil},
		{"where the shell stands is unknown: pushd", `pushd docs; cat a.md`, nil},
		{"where the shell stands is unknown: a condition", `if true; then cd docs; fi; cat README.md`, nil},
		{"a loop is not followed", `for f in docs/a.md docs/b.md; do cat "$f"; done`, nil},
		{"a name that takes a variable, a command or a home", `cat "$f" "${p}README.md" $(ls) ~/README.md`, nil},
		{"a here-document", "cat <<EOF > docs/a.md\ntext\nEOF", nil},
		{"outside the script's directory", `cat ../outside/README.md /outside/README.md /etc/passwd`, nil},
		{"not a script", `cat 'unterminated`, nil},
		{"past the bound", "cat README.md " + strings.Repeat("#", scriptBytes), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := &tree{files: files}
			if got := scriptReads(tc.script, dir, fs.isFile); !slices.Equal(got, tc.want) {
				t.Errorf("%s\n got  %v\n want %v", tc.script, got, tc.want)
			}
			for _, path := range fs.asked {
				if !strings.HasPrefix(path, dir+"/") {
					t.Errorf("%s\n asked the filesystem about %q, outside %s", tc.script, path, dir)
				}
			}
		})
	}
}

// A script is examined within bounds: a brace range that names a million
// files asks about none of them, and a long list asks about its first names.
func TestAScriptIsExaminedWithinBounds(t *testing.T) {
	fs := &tree{}
	if got := scriptReads(`cat a{1..1000000}.md README.md`, "/w", fs.isFile); got != nil || len(fs.asked) != 1 {
		t.Fatalf("a brace range: stated %v after asking about %d names", got, len(fs.asked))
	}
	fs = &tree{}
	scriptReads("cat"+strings.Repeat(" a.md", 2*scriptNames), "/w", fs.isFile)
	if len(fs.asked) != scriptNames {
		t.Fatalf("a long list: asked about %d names, want %d", len(fs.asked), scriptNames)
	}
	if got := scriptReads(`cat README.md`, "relative", fs.isFile); got != nil {
		t.Fatalf("a script with no known directory stated %v", got)
	}
}

// Through the read loop and the engine, with the real filesystem: a recorded
// script (codex-cli 0.177.4; the directory is the test's) leaves a touch for
// each file its reading commands name, where it left none.
func TestARecordedScriptLeavesTouches(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"services/api/tools.go", "services/api/codex.go", "packages/bridge.ts"} {
		if err = os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o700); err == nil {
			err = os.WriteFile(filepath.Join(dir, name), nil, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	script := "nl -ba services/api/tools.go | sed -n '84,184p'; nl -ba services/api/codex.go | sed -n '1180,1204p'; sed -n '83,123p' packages/bridge.ts; git --no-optional-locks status --porcelain"
	item := map[string]any{"type": "commandExecution", "id": "exec-1", "command": "/bin/zsh -lc " + script, "cwd": dir, "status": "inProgress",
		"commandActions": []map[string]string{{"type": "unknown", "command": script}}}
	line, _ := json.Marshal(map[string]any{"method": "item/started", "params": map[string]any{"threadId": "thread-1", "turnId": "turn-1", "item": item}})
	file := filepath.Join(t.TempDir(), "script.jsonl")
	if err = os.WriteFile(file, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIXTURE_REPLAY", file)
	self, _ := os.Executable()
	spool, err := journal.Open(filepath.Join(t.TempDir(), "session"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(context.Background(), Adapter{Binary: self}, agent.Open{ID: "execution", Cwd: dir, Host: &agent.Hosting{Root: fixtureRoot(t)}}, spool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close(); _ = spool.Dispose() })
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err = e.Apply(ctx, agent.Operation{ID: "go", Kind: agent.Message, Text: "go"}); err != nil {
		t.Fatal(err)
	}
	for cursor := uint64(0); ; {
		r, err := e.Events(ctx, cursor)
		if err != nil {
			t.Fatalf("before the main agent's turn ended: %v", err)
		}
		var ev agent.Event
		if err = json.Unmarshal(r.Value, &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Type == "turn_ended" {
			break
		}
		cursor = r.Sequence
	}
	var got []string
	for _, touch := range e.Touches() {
		if touch.Kind != "read" || touch.AgentID != "root" {
			t.Errorf("unexpected touch %+v", touch)
		}
		got = append(got, touch.Path)
	}
	want := []string{filepath.Join(dir, "services/api/tools.go"), filepath.Join(dir, "services/api/codex.go"), filepath.Join(dir, "packages/bridge.ts")}
	if !slices.Equal(got, want) {
		t.Fatalf("touches\n got  %v\n want %v", got, want)
	}
}
