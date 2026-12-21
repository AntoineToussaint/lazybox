package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
)

// Examples from a recorded codex-cli 0.177.4 run and constructed edge cases.
func TestAScriptStatesTheFilesItsReadingCommandsName(t *testing.T) {
	const dir = "/w"
	for _, tc := range []struct {
		name, script string
		want         []string
	}{
		{"a read beside commands Codex does not summarise", `pwd; ls -a ..; cat README.md; rg --files -g 'AGENTS*.md'`, []string{"/w/README.md"}},
		{"the same read alone", `cat README.md`, []string{"/w/README.md"}},
		{"numbered and cut to a range", `nl -ba api/tools.go | sed -n '84,184p'; nl -ba api/codex.go | sed -n '1180,1204p'; sed -n '83,123p' docs/a.md; git --no-optional-locks status --porcelain`, []string{"/w/api/tools.go", "/w/api/codex.go", "/w/docs/a.md"}},
		{"several ranges of one file", `sed -n '650,665p;1279,1321p;1410,1424p' api/tools.go`, []string{"/w/api/tools.go"}},
		{"braces and globs", `head -40 docs/{a,b}.md; cat docs/*.md`, nil},
		{"quoted", `cat "docs/a.md" 'docs/b.md'`, []string{"/w/docs/a.md", "/w/docs/b.md"}},
		{"line counts are not inputs", `head -n 40 docs/a.md; tail -n 99 docs/b.md`, []string{"/w/docs/a.md", "/w/docs/b.md"}},
		{"line limits, numbering and literal spaces", `head -n5 "a b"; tail -c 22 README.md; cat -n -- readme`, []string{"/w/a b", "/w/README.md", "/w/readme"}},
		{"pagers and bat", `less a; more b; bat c; batcat d`, []string{"/w/a", "/w/b", "/w/c", "/w/d"}},
		{"option arguments", `less -o docs/a.md; bat --theme docs/b.md; nl -s README.md; tail -c 40`, nil},
		{"dynamic sed program", `sed -n "$extra" '1,5p' docs/a.md`, nil},
		{"parameter defaults and substitutions", `cat "${path:-README.md}" "$((20+20))" $(echo README.md)`, nil},
		{"conditional directory", `true && cd docs; cat README.md`, nil},
		{"failure branch", `cd docs || cat README.md`, nil},
		{"arbitrary code", `eval "$change"; cat README.md`, nil},
		{"a failed read is still an attempt", `cat missing.md`, []string{"/w/missing.md"}},
		{"the literal name of a link", `cat link.md`, []string{"/w/link.md"}},
		{"redirected", `cat docs/a.md > docs/new.md`, []string{"/w/docs/a.md"}},

		{"after a cd", `cd docs && cat README.md a.md`, []string{"/w/docs/README.md", "/w/docs/a.md"}},
		{"a cd that may fail", `cd docs; head -5 a.md; cd ..; cat README.md`, nil},
		{"a cd in a subshell stays there", `(cd docs && cat a.md); cat README.md`, []string{"/w/docs/a.md", "/w/README.md"}},
		{"a cd in a pipe stays there", `cd docs | cat; cat README.md`, []string{"/w/README.md"}},
		{"a cd at the end of a pipe might change the shell", `pwd | cd docs; cat README.md`, nil},
		{"no directories or standard input", `cat .; cat docs/; cat -`, nil},
		{"directory operands below root", `cat docs/.; cat docs/sub/..; cd docs && cat .`, nil},
		{"a parent path ending in a file", `cd docs && cat ../README.md`, []string{"/w/README.md"}},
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
			if got := scriptReads(tc.script, dir); !slices.Equal(got, tc.want) {
				t.Errorf("%s\n got  %v\n want %v", tc.script, got, tc.want)
			}
		})
	}
}

func TestAScriptIsExaminedWithinBounds(t *testing.T) {
	if got := scriptReads(`cat a{1..1000000}.md; cat README.md`, "/w"); !slices.Equal(got, []string{"/w/README.md"}) {
		t.Fatalf("a brace range: %v", got)
	}
	if got := scriptReads("cat"+strings.Repeat(" a", 500), "/w"); len(got) != agent.ToolFilesLimit {
		t.Fatalf("a long operand list produced %d names", len(got))
	}
	if got := scriptReads(`cat README.md`, "relative"); got != nil {
		t.Fatalf("a script with no known directory stated %v", got)
	}
}

// A recorded script (codex-cli 0.177.4) through the read loop and engine.
// The files need not exist when the Runner processes the announcement.
func TestARecordedScriptLeavesTouches(t *testing.T) {
	dir := t.TempDir()
	script := "nl -ba services/api/tools.go | sed -n '84,184p'; nl -ba services/api/codex.go | sed -n '1180,1204p'; sed -n '83,123p' packages/bridge.ts; git --no-optional-locks status --porcelain"
	item := map[string]any{"type": "commandExecution", "id": "exec-1", "command": "/bin/zsh -lc " + script, "cwd": dir, "status": "inProgress",
		"commandActions": []map[string]string{{"type": "unknown", "command": script}}}
	line, _ := json.Marshal(map[string]any{"method": "item/started", "params": map[string]any{"threadId": "thread-1", "turnId": "turn-1", "item": item}})
	file := filepath.Join(t.TempDir(), "script.jsonl")
	if err := os.WriteFile(file, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	e := replayed(t, file)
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
