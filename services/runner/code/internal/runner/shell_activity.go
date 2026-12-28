package runner

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	"mvdan.cc/sh/v3/syntax"
)

// ShellActivity is a display-only observation. Only labels from a fixed
// vocabulary leave the Runner. A result belongs to the entire shell call.
type ShellActivity struct {
	Sequence, At                                int64
	AgentID, Station, Label, State, Observation string
	callID                                      string
	inspect                                     bool
}

type shellActivityLog struct {
	mu       sync.Mutex
	sequence int64
	rows     []ShellActivity
}

func (e *Execution) ShellActivity() []ShellActivity {
	l := &e.shellActivity
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.rows)
}

// The same tool hook that recognizes pull requests receives separate input
// and result events. Tool IDs are scoped to the reporting agent.
func (l *shellActivityLog) observe(id string, c toolCall) {
	if c.Type != "tool_call" || c.ID == "" || len(c.ID) > 512 {
		return
	}
	if id == "" {
		id = "root"
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	done := c.Status == "completed" || c.Status == "failed"
	for i := len(l.rows) - 1; i >= 0; i-- {
		row := &l.rows[i]
		if row.AgentID == id && row.callID == c.ID {
			if done {
				row.finish(c)
			}
			return
		}
	}
	command := agent.ShellCommand(c.Name, c.Input)
	if command == "" {
		return
	}
	station, label, inspect := describeShell(command)
	at := time.Now().UnixMilli()
	l.sequence = max(l.sequence+1, at)
	row := ShellActivity{Sequence: l.sequence, At: at, AgentID: id, Station: station, Label: label, State: "requested", callID: c.ID, inspect: inspect}
	if done {
		row.finish(c)
	}
	const limit = 64
	if len(l.rows) == limit {
		l.rows = slices.Delete(l.rows, 0, 1)
	}
	l.rows = append(l.rows, row)
}

func (row *ShellActivity) finish(c toolCall) {
	if row.State != "requested" {
		return
	}
	row.State = c.Status
	if row.inspect && c.Status == "completed" {
		row.Observation = inspection(row.Label, c.output())
	}
}

// An unknown command is still an execution. Never use a path, flag, arbitrary
// verb, or a quoted argument as its label. In a chain report the first
// recognized operation as part of the script, without claiming it succeeded.
func describeShell(command string) (string, string, bool) {
	const generic = "Shell command"
	if len(command) > 16<<10 || strings.ContainsRune(command, 0) {
		return "run", generic, false
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return "run", generic, false
	}
	if len(file.Stmts) == 1 {
		if call, ok := file.Stmts[0].Cmd.(*syntax.CallExpr); ok && len(call.Args) == 3 {
			switch filepath.Base(call.Args[0].Lit()) {
			case "sh", "bash", "zsh":
				if flag := call.Args[1].Lit(); flag == "-lc" || flag == "-c" {
					script := agent.LiteralArg(call.Args[2])
					if script == "" {
						return "run", generic, false
					}
					file, err = syntax.NewParser().Parse(strings.NewReader(script), "")
					if err != nil {
						return "run", generic, false
					}
				}
			}
		}
	}
	var visit func(*syntax.Stmt) (string, string)
	visit = func(s *syntax.Stmt) (string, string) {
		switch cmd := s.Cmd.(type) {
		case *syntax.BinaryCmd:
			if station, label := visit(cmd.X); station != "" {
				return station, label
			}
			return visit(cmd.Y)
		case *syntax.CallExpr:
			return operationLabel(cmd.Args)
		}
		return "", ""
	}
	for _, stmt := range file.Stmts {
		station, label := visit(stmt)
		if station == "" {
			continue
		}
		call, simple := stmt.Cmd.(*syntax.CallExpr)
		if len(file.Stmts) != 1 || !simple || stmt.Background || stmt.Negated {
			return station, "Script with " + label, false
		}
		inspect := station == "devbox" && len(stmt.Redirs) == 0 && slices.ContainsFunc(call.Args, func(w *syntax.Word) bool { return w.Lit() == "--json" })
		return station, label, inspect
	}
	return "run", generic, false
}

func operationLabel(words []*syntax.Word) (string, string) {
	if len(words) == 0 {
		return "", ""
	}
	name := filepath.Base(words[0].Lit())
	args := words[1:]
	if name == "lazybox" && len(args) > 2 && args[0].Lit() == "run" {
		args = args[1:]
		for len(args) > 0 && slices.Contains([]string{"--raw", "--background", "--wait"}, args[0].Lit()) {
			args = args[1:]
		}
		if len(args) < 2 || args[0].Lit() != "--" {
			return "", ""
		}
		name, args = filepath.Base(args[1].Lit()), args[2:]
	}
	if name == "git" {
		for len(args) > 0 {
			flag := args[0].Lit()
			if flag == "-C" || flag == "-c" {
				if len(args) < 2 {
					break
				}
				args = args[2:]
				continue
			}
			if flag != "--no-optional-locks" && flag != "--no-pager" {
				break
			}
			args = args[1:]
		}
	}
	verb := ""
	if len(args) > 0 {
		verb = args[0].Lit()
	}
	switch name {
	case "git":
		switch verb {
		case "add", "branch", "checkout", "cherry-pick", "clone", "commit", "diff", "fetch", "log", "merge", "pull", "push", "rebase", "reset", "restore", "revert", "show", "stash", "status", "switch", "tag", "worktree":
			return "git", "git " + verb
		}
		return "git", "Git command"
	case "gh":
		switch verb {
		case "pr", "run", "workflow", "release", "issue":
			return "delivery", "gh " + verb
		}
	case "devbox", "dev-cluster":
		switch verb {
		case "list", "up", "down", "build", "deploy", "reset", "status", "check", "solutions", "extend":
			return "devbox", "devbox " + verb
		}
		return "devbox", "Devbox command"
	case "docker", "podman", "kind", "codefly":
		return "local", name
	case "kubectl", "helm", "terraform":
		return "delivery", name
	case "npm", "pnpm", "yarn", "go", "make", "cargo", "uv", "pytest", "bun":
		if verb == "run" && len(args) > 1 {
			verb = args[1].Lit()
		}
		switch verb {
		case "test", "build", "check", "lint", "typecheck", "install", "vet":
			return "run", name + " " + verb
		case "start", "dev", "serve", "platform", "playground":
			return "local", name + " " + verb
		}
		return "run", name
	}
	return "", ""
}

// Only a complete v1 inspection is evidence. Counts describe the observed
// scope, and an HTTPS check cannot establish application sign-in.
func inspection(label, output string) string {
	type identity struct{ Name, Cluster, Location string }
	type workload struct {
		Name, Namespace, Kind string
		Ready                 *int `json:"ready"`
		Desired               *int `json:"desired"`
	}
	var record struct {
		Target, Box identity
		Code        string
		Version     int        `json:"schema_version"`
		Scope       string     `json:"kubernetes_scope"`
		Platform    []workload `json:"platform_workloads"`
		Solutions   []workload `json:"solution_workloads"`
		Healthy     *bool      `json:"https_health"`
		SignIn      string     `json:"app_sign_in"`
	}
	if len(output) > 32768 || json.Unmarshal([]byte(output), &record) != nil || record.Version != 1 || record.SignIn != "not_tested" {
		return ""
	}
	// Reject an error envelope, a partial target or mixed inspection types.
	if record.Code != "" || record.Target.Name == "" || record.Target.Cluster == "" || record.Target.Location == "" {
		return ""
	}
	if label == "devbox check" && record.Healthy != nil && record.Scope == "" {
		if *record.Healthy {
			return "HTTPS passed · sign-in untested"
		}
		return "HTTPS failed"
	}
	if label != "devbox status" || record.Box != record.Target || record.Healthy != nil {
		return ""
	}
	var scope string
	switch record.Scope {
	case "unavailable":
		return "Workload access unavailable"
	case "platform_namespace":
		scope = "Platform namespace"
	case "all_namespaces":
		scope = "All namespaces"
	default:
		return ""
	}
	if record.Platform == nil || record.Solutions == nil {
		return ""
	}
	total, ready := 0, 0
	for _, w := range append(record.Platform, record.Solutions...) {
		if w.Name == "" || w.Namespace == "" || (w.Kind != "Deployment" && w.Kind != "StatefulSet") {
			return ""
		}
		if w.Ready == nil || w.Desired == nil || *w.Ready < 0 || *w.Desired < 0 {
			return ""
		}
		if *w.Desired == 0 && *w.Ready == 0 {
			continue
		}
		total++
		if *w.Ready == *w.Desired {
			ready++
		}
	}
	if total == 0 {
		return scope + " · no active workloads observed"
	}
	return fmt.Sprintf("%s · %d of %d workloads ready", scope, ready, total)
}
