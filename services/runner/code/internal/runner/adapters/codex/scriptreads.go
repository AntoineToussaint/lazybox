package codex

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"mvdan.cc/sh/v3/syntax"
)

// Codex collapses an entire script to one unknown action when it cannot
// summarize even one command. Recover literal input names from simple
// readers. This describes intent on item start, even on a delayed replay.
// Never run shell expansions or consult the Runner's filesystem.
const scriptBytes = 16 << 10

func scriptReads(script, dir string) []string {
	if !filepath.IsAbs(dir) || len(dir) > agent.ToolFilePathLimit || len(script) > scriptBytes || strings.ContainsRune(script, 0) {
		return nil
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return nil
	}
	r := scriptReader{root: filepath.Clean(dir)}
	r.run(file.Stmts, r.root)
	return r.files
}

type scriptReader struct {
	root  string
	files []string
}

// An empty directory means only absolute names are usable. A plain cd
// can fail, so follow it only on the success side of an &&.
func (r *scriptReader) run(stmts []*syntax.Stmt, dir string) string {
	for _, stmt := range stmts {
		if after := r.command(stmt.Cmd, dir); !stmt.Background {
			dir = after
		}
	}
	return dir
}

func (r *scriptReader) command(cmd syntax.Command, dir string) string {
	switch c := cmd.(type) {
	case nil:
		return dir
	case *syntax.BinaryCmd:
		if c.Op == syntax.Pipe || c.Op == syntax.PipeAll {
			r.command(c.X.Cmd, dir)
			// Some shells run the final stage in the current shell.
			return r.command(c.Y.Cmd, dir)
		}
		after := r.command(c.X.Cmd, dir)
		next := after
		if call, ok := c.X.Cmd.(*syntax.CallExpr); ok && c.Op == syntax.AndStmt && !c.X.Negated &&
			len(call.Args) == 2 && call.Args[0].Lit() == "cd" && len(call.Assigns) == 0 {
			if name := literalArg(call.Args[1]); name != "" && !strings.HasPrefix(name, "-") && !strings.HasPrefix(name, "+") {
				next = fromDir(dir, name)
			}
		}
		// The right side can be skipped. A change leaves the base uncertain.
		if r.command(c.Y.Cmd, next) != after {
			return ""
		}
		return after
	case *syntax.Block:
		return r.run(c.Stmts, dir)
	case *syntax.Subshell:
		r.run(c.Stmts, dir)
		return dir
	case *syntax.CallExpr:
		if len(c.Args) == 0 {
			return dir
		}
		name := literalArg(c.Args[0])
		switch name {
		case "", "cd", "chdir", "pushd", "popd", ".", "source", "eval", "builtin", "command":
			return ""
		case "cat", "bat", "batcat", "less", "more", "head", "tail", "nl", "sed":
			for _, operand := range readOperands(name, c.Args[1:]) {
				if base := filepath.Base(operand); base == "." || base == ".." || strings.HasSuffix(operand, "/") {
					continue
				}
				if len(r.files) == agent.ToolFilesLimit {
					break
				}
				path := fromDir(dir, operand)
				if path == "" || len(path) > agent.ToolFilePathLimit {
					continue
				}
				if rel, err := filepath.Rel(r.root, path); err == nil && rel != "." && filepath.IsLocal(rel) {
					r.files = append(r.files, path)
				}
			}
		}
		return dir
	default:
		// Loops, conditionals and functions can change the directory.
		return ""
	}
}

func fromDir(dir, name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, name)
}

var (
	sedPrints  = regexp.MustCompile(`^\d+(,\d+)?p(;\d+(,\d+)?p)*$`)
	lineCount  = regexp.MustCompile(`^[0-9]+$`)
	shortCount = regexp.MustCompile(`^-(n|c)?[0-9]+$`)
)

// Only consume options whose argument positions we know. Never shift
// arguments past an expansion or treat an option value as a file.
func readOperands(name string, words []*syntax.Word) []string {
	args := make([]string, len(words))
	for i, w := range words {
		args[i] = literalArg(w)
		if args[i] == "" {
			return nil
		}
	}
	if len(args) == 0 {
		return nil
	}
	switch name {
	case "sed":
		if len(args) < 3 || args[0] != "-n" || !sedPrints.MatchString(args[1]) {
			return nil
		}
		args = args[2:]
	case "head", "tail":
		if shortCount.MatchString(args[0]) {
			args = args[1:]
		} else if len(args) > 1 && (args[0] == "-n" || args[0] == "-c") && lineCount.MatchString(args[1]) {
			args = args[2:]
		}
	case "nl":
		if args[0] == "-ba" {
			args = args[1:]
		}
	case "cat":
		if args[0] == "-n" {
			args = args[1:]
		}
	}
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") || strings.HasPrefix(arg, "+") {
			return nil
		}
	}
	return args
}

// Accept a single literal or a simple quoted word. Skip text that
// requires the shell to interpret escapes, patterns or substitutions.
func literalArg(w *syntax.Word) string {
	if len(w.Parts) != 1 {
		return ""
	}
	switch p := w.Parts[0].(type) {
	case *syntax.Lit:
		if !strings.ContainsAny(p.Value, "\\*?[]{}~") {
			return p.Value
		}
	case *syntax.SglQuoted:
		if !p.Dollar {
			return p.Value
		}
	case *syntax.DblQuoted:
		if value := (&syntax.Word{Parts: p.Parts}).Lit(); !p.Dollar && !strings.Contains(value, "\\") {
			return value
		}
	}
	return ""
}
