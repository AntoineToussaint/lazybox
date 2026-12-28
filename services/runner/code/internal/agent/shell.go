package agent

import (
	"encoding/json"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ShellCommand extracts only a recognized shell tool's executable input.
// Tool descriptions and other text are never interpreted as commands.
func ShellCommand(name string, input []byte) string {
	switch name {
	case "Shell command", "Bash", "exec_command":
		var command string
		if json.Unmarshal(input, &command) != nil {
			var args struct{ Command, Cmd string }
			if json.Unmarshal(input, &args) != nil {
				return ""
			}
			command = args.Command
			if command == "" {
				command = args.Cmd
			}
		}
		return command
	}
	return ""
}

// LiteralArg accepts a single literal or a simple quoted word. Skip text that
// requires the shell to interpret escapes, patterns or substitutions.
func LiteralArg(w *syntax.Word) string {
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
