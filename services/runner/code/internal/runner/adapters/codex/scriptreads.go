package codex

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/expand"
	"mvdan.cc/sh/v3/syntax"
)

// Codex says what a command line reads only when it can summarise all of it:
// one command it does not know (pwd, git status) and the whole script is
// reported as a single unknown action, the reads inside it included. Agents
// chain commands, so most of what they read went unstated.
//
// scriptReads recovers the plain cases from the script itself: the files
// named to a command that prints files and changes nothing. It does not learn
// what other tools do with their arguments. A search (rg, grep) names
// patterns and folders, and a command that may change a file says nothing of
// what it read: neither states a file here.

// readers print the files they are given. These are the commands Codex
// reports as a read when one of them is the whole command line.
var readers = []string{"cat", "bat", "batcat", "less", "more", "head", "tail", "nl"}

// sedPrints matches the one sed script taken for a read, after -n: print
// line ranges ("10,20p", "1,5p;40p").
var sedPrints = regexp.MustCompile(`^\d+(,\d+)?p(;\d+(,\d+)?p)*$`)

// Bounds of what one script is examined for: its bytes, and the names its
// reading commands are asked about (each costs a look at the filesystem).
const (
	scriptBytes = 16 << 10
	scriptNames = 256
)

// literal expands a word with nothing but its own text: quoting and braces.
// An unset variable is an error, and no variable is set.
var literal = &expand.Config{NoUnset: true}

// scriptReads returns the files the reading commands of script name, as
// absolute paths, for a script run in dir. Only a name in dir or below it is
// looked at, and isFile says whether it is a file: the option values and line
// counts among a command's arguments are not.
//
// A relative name is taken from where the script stands, following the cd
// commands that say so in plain words. After anything else that may move it
// (a loop, a condition, pushd, a cd to a variable) relative names are no
// longer stated: a same-named file elsewhere would be a wrong answer.
func scriptReads(script, dir string, isFile func(string) bool) []string {
	if !filepath.IsAbs(dir) || len(script) > scriptBytes {
		return nil
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return nil
	}
	r := scriptReader{root: filepath.Clean(dir), isFile: isFile, names: scriptNames}
	r.run(file.Stmts, r.root)
	return r.files
}

type scriptReader struct {
	root   string
	isFile func(string) bool
	names  int // names still allowed a look at the filesystem
	files  []string
}

// run follows statements from dir and returns where they leave the shell,
// "" when that cannot be told.
func (r *scriptReader) run(stmts []*syntax.Stmt, dir string) string {
	for _, stmt := range stmts {
		// A command in the background moves a shell of its own.
		if after := r.command(stmt.Cmd, dir); !stmt.Background {
			dir = after
		}
	}
	return dir
}

func (r *scriptReader) command(cmd syntax.Command, dir string) string {
	switch c := cmd.(type) {
	case nil: // redirections alone
		return dir
	case *syntax.CallExpr:
		return r.call(c, dir)
	case *syntax.BinaryCmd:
		if c.Op == syntax.Pipe || c.Op == syntax.PipeAll {
			// Each side of a pipe runs in a shell of its own.
			r.command(c.X.Cmd, dir)
			r.command(c.Y.Cmd, dir)
			return dir
		}
		return r.command(c.Y.Cmd, r.command(c.X.Cmd, dir))
	case *syntax.Block:
		return r.run(c.Stmts, dir)
	case *syntax.Subshell:
		r.run(c.Stmts, dir)
		return dir
	default:
		// A loop, a condition, a function: what runs in it is not followed.
		return ""
	}
}

// call states the files a reading command names, and follows a cd.
func (r *scriptReader) call(call *syntax.CallExpr, dir string) string {
	if len(call.Args) == 0 {
		return dir // assignments alone
	}
	name, named := words(call.Args[:1])
	if !named || len(name) != 1 {
		return dir
	}
	args, plain := words(call.Args[1:])
	switch {
	case name[0] == "cd":
		if !plain || len(args) != 1 || option(args[0]) {
			return "" // home, the previous directory, or somewhere only the shell knows
		}
		if filepath.IsAbs(args[0]) {
			return filepath.Clean(args[0])
		}
		if dir == "" {
			return ""
		}
		return filepath.Join(dir, args[0])
	case name[0] == "pushd" || name[0] == "popd":
		return ""
	case slices.Contains(readers, name[0]):
		r.state(args, dir)
	case name[0] == "sed" && len(args) > 2 && args[0] == "-n" && sedPrints.MatchString(args[1]) && !slices.ContainsFunc(args[2:], option):
		r.state(args[2:], dir)
	}
	return dir
}

func option(arg string) bool { return strings.HasPrefix(arg, "-") }

// state keeps each of names that is a file in the script's directory or
// below it. Nothing outside that directory is looked at.
func (r *scriptReader) state(names []string, dir string) {
	for _, name := range names {
		if option(name) || (dir == "" && !filepath.IsAbs(name)) {
			continue
		}
		path := filepath.Clean(name)
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		inside, err := filepath.Rel(r.root, path)
		if err != nil || !filepath.IsLocal(inside) || r.names == 0 {
			continue
		}
		if r.names--; r.isFile(path) {
			r.files = append(r.files, path)
		}
	}
}

// words are the arguments that are plain text once quoting and braces are
// expanded. One that needs a variable, a command's output or a home directory
// is left out, and plain is then false.
func words(args []*syntax.Word) (out []string, plain bool) {
	plain = true
	for _, word := range args {
		if lit, ok := word.Parts[0].(*syntax.Lit); ok && strings.HasPrefix(lit.Value, "~") {
			plain = false
			continue
		}
		before := len(out)
		for field, err := range expand.FieldsSeq(literal, word) {
			if err != nil || len(out) == before+scriptNames {
				out, plain = out[:before], false
				break
			}
			out = append(out, field)
		}
	}
	return out, plain
}

// regularFile reports whether path is a file, as the adapter asks the
// filesystem; a name that is a link to a file is one, as it is to the command.
func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
