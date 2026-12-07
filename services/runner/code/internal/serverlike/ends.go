package serverlike

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Ends reports whether a shell script is a run that ends by itself whatever
// it opens meanwhile: a test suite, a check, a build. Such a run often
// listens on a port (a test's own server, a browser suite's preview), and a
// port alone would read as a server: `lazybox run` keeps waiting for it
// instead of moving it to the background, where its result reaches nobody
// who is waiting for it.
//
// The last simple command decides (`cd web && npm test` ends; `npm test &&
// ./serve` does not), and nothing in the script may look like a server.
func Ends(script string) (bool, string) {
	if looks, _ := Match(script); looks {
		return false, ""
	}
	commands := simpleCommands(script)
	for i := len(commands) - 1; i >= 0; i-- {
		w := words(commands[i])
		if len(w) == 0 {
			continue
		}
		if ends(w) {
			return true, strings.TrimSpace(commands[i])
		}
		return false, ""
	}
	return false, ""
}

// EndsArgv is Ends for a command line, read as MatchArgv reads it.
func EndsArgv(argv []string) (bool, string) {
	if len(argv) >= 3 {
		switch path.Base(argv[0]) {
		case "sh", "bash", "zsh", "dash", "fish":
			for i := 1; i < len(argv)-1; i++ {
				if f := argv[i]; strings.HasPrefix(f, "-") && strings.Contains(f, "c") {
					return Ends(argv[i+1])
				}
			}
		}
	}
	return Ends(strings.Join(argv, " "))
}

// endingTask is a task name that checks or builds: test, test:ui, check,
// check-generated, lint, typecheck, build, e2e, fmt-check.
var endingTask = regexp.MustCompile(`^(tests?|t|check|lint|typecheck|build|e2e|ci|verify|fmt|format|generate|vet|coverage)([-_:.].*)?$`)

// endingScript is a script file named for what it does: test-settings.mjs,
// release-gates.mjs, check_generated.py, run-e2e.sh.
var endingScript = regexp.MustCompile(`(^|[-_.])(tests?|spec|check|gates?|e2e|lint)([-_.]|$)`)

// testers are programs that run a suite and end.
var testers = set("pytest", "jest", "mocha", "ava", "rspec", "phpunit", "ctest", "tox", "nox", "tsc", "eslint", "golangci-lint", "buf")

// endingSubcommands are a program's arguments that make it a run that ends.
var endingSubcommands = map[string][]string{
	"go":         {"test", "vet", "build"},
	"cargo":      {"test", "nextest", "build", "check", "clippy"},
	"vitest":     {"run"},
	"playwright": {"test"},
	"cypress":    {"run"},
	"deno":       {"test", "check", "lint"},
	"bun":        {"test"},
	"swift":      {"test", "build"},
	"dotnet":     {"test", "build"},
	"mvn":        {"test", "verify", "package"},
	"mix":        {"test"},
}

func ends(w []string) bool {
	program, args := w[0], w[1:]
	first := ""
	if len(args) > 0 {
		first = strings.ToLower(args[0])
	}
	switch program {
	case "npm", "pnpm", "yarn", "bun", "turbo":
		task := first
		if (task == "run" || task == "run-script") && len(args) > 1 {
			task = strings.ToLower(args[1])
		}
		if endingTask.MatchString(task) {
			return true
		}
	case "make", "just", "task", "gradle", "gradlew", "nx":
		// Every target named checks or builds: `make check test-environments`.
		targets := 0
		for _, a := range args {
			if strings.HasPrefix(a, "-") || assignment.MatchString(a) {
				continue
			}
			if !endingTask.MatchString(strings.ToLower(a)) {
				return false
			}
			targets++
		}
		return targets > 0
	case "node", "python", "python3", "bash", "sh", "zsh", "ruby", "tsx", "ts-node":
		if program == "node" && slices.Contains(args, "--test") {
			return true
		}
		for i, a := range args {
			if strings.HasPrefix(program, "python") && a == "-m" && i+1 < len(args) {
				return args[i+1] == "pytest" || args[i+1] == "unittest"
			}
			if !strings.HasPrefix(a, "-") {
				// The script it runs: the first argument that is not a flag.
				return endingScript.MatchString(strings.ToLower(path.Base(a)))
			}
		}
		return false
	}
	if testers[program] {
		return true
	}
	for _, s := range endingSubcommands[program] {
		if s == first {
			return true
		}
	}
	return false
}
