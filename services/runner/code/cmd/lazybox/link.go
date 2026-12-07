package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/installation"
	"golang.org/x/sys/unix"
)

// `lazybox link` puts this release's CLI on PATH and installs its shell
// completions, without sudo; `lazybox uninstall` takes back exactly what it
// created, from the record it keeps (links.json in the support directory).

type linkRecord struct {
	Links       []string `json:"links"`
	Completions []string `json:"completions"`
}

func recordPath(p installation.Paths) string { return filepath.Join(p.Support, "links.json") }

func readRecord(p installation.Paths) linkRecord {
	var r linkRecord
	if data, err := os.ReadFile(recordPath(p)); err == nil {
		_ = json.Unmarshal(data, &r)
	}
	return r
}

func writeRecord(p installation.Paths, r linkRecord) error {
	if err := os.MkdirAll(p.Support, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(recordPath(p), append(data, '\n'), 0o600)
}

func writable(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir() && unix.Access(dir, unix.W_OK) == nil
}

// linkDirectory is where the CLI is linked: /usr/local/bin when this person
// can write it without sudo, otherwise ~/.local/bin (created).
func linkDirectory(home string) string {
	if writable("/usr/local/bin") {
		return "/usr/local/bin"
	}
	return filepath.Join(home, ".local", "bin")
}

// completionFile is where a shell loads a user-installed completion from.
func completionFile(shell, home, xdgData string) (path, hint string) {
	if xdgData == "" || !filepath.IsAbs(xdgData) {
		xdgData = filepath.Join(home, ".local", "share")
	}
	switch shell {
	case "zsh":
		for _, dir := range []string{"/opt/homebrew/share/zsh/site-functions", "/usr/local/share/zsh/site-functions"} {
			if writable(dir) {
				return filepath.Join(dir, "_lazybox"), ""
			}
		}
		dir := filepath.Join(xdgData, "zsh", "site-functions")
		return filepath.Join(dir, "_lazybox"), "add `fpath=(" + dir + " $fpath)` before `compinit` in ~/.zshrc"
	case "bash":
		return filepath.Join(xdgData, "bash-completion", "completions", "lazybox"), "needs bash-completion 2 (`brew install bash-completion@2`)"
	case "fish":
		return filepath.Join(home, ".config", "fish", "completions", "lazybox.fish"), ""
	}
	return "", ""
}

// ourCLI reports a link that points at a Lazybox release's CLI: this one, or
// an older copy of the app or of a Linux release (a link left by a previous
// install is replaced).
func ourCLI(link, cli string) bool {
	target, err := filepath.EvalSymlinks(link)
	if err != nil {
		target, err = os.Readlink(link)
		if err != nil {
			return false
		}
	}
	return target == cli || strings.HasSuffix(target, "/Contents/Resources/runtime/bin/lazybox") || linuxReleaseCLI.MatchString(target)
}

// linuxReleaseCLI is the CLI of a Linux release unpacked where the
// documentation puts it: …/lazybox/runner/versions/<version>/bin/lazybox.
var linuxReleaseCLI = regexp.MustCompile(`/lazybox/runner/versions/[^/]+/bin/lazybox$`)

// replaceWithLink points link at target atomically: a new symlink renamed
// over whatever was there.
func replaceWithLink(link, target string) error {
	temporary := link + ".lazybox-new"
	_ = os.Remove(temporary)
	if err := os.Symlink(target, temporary); err != nil {
		return err
	}
	if err := os.Rename(temporary, link); err != nil {
		_ = os.Remove(temporary)
		return err
	}
	return nil
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

type linkResult struct {
	Link       string `json:"link"`
	Target     string `json:"target"`
	Completion string `json:"completion,omitempty"`
	// OnPath and Shadow are judged against the person's login-shell PATH
	// (personPath), not this process's.
	OnPath bool `json:"onPath"`
	// Shadow is another `lazybox` that comes first on that PATH, so typing
	// `lazybox` runs it: what it is and the fix.
	Shadow *shadow `json:"shadow,omitempty"`
	// Removed lists links to this CLI by the second name an earlier build
	// made (lazybox-v2), which linking takes away: there is one command.
	Removed []string `json:"removed,omitempty"`
	// PathProblem: the login shell's PATH could not be read, so this process's was used.
	PathProblem string   `json:"pathProblem,omitempty"`
	Hints       []string `json:"hints,omitempty"`
	DryRun      bool     `json:"dryRun,omitempty"`
}

func (c *cli) link(args []string) error {
	if len(args) > 0 && linkSubcommands[args[0]] {
		return c.linkRemote(args)
	}
	if looksLikeItemURL(args) {
		return c.linkItem(args)
	}
	if c.insideLazybox() {
		fmt.Fprintln(c.stderr, itemsUsage)
		return fail(exitUsage, "in an agent, lazybox link takes the URL of a pull request or issue to track: lazybox link https://github.com/OWNER/REPO/pull/N")
	}
	f := c.flags("link")
	dir := f.String("dir", "", "directory to link lazybox into (default /usr/local/bin when writable, else ~/.local/bin)")
	shell := f.String("shell", "", "shell to install completions for: zsh, bash or fish (default: your login shell)")
	noCompletions := f.Bool("no-completions", false, "do not install shell completions")
	force := f.Bool("force", false, "replace a lazybox in that directory that is not a Lazybox release's")
	dryRun := f.Bool("dry-run", false, "say what would change, change nothing")
	removeOlder := f.Bool("remove-older", false, "remove an older Lazybox installed by Homebrew that comes first on your PATH: runs `brew uninstall --formula lazybox`, after asking")
	yes := f.Bool("yes", false, "with --remove-older: do not ask for confirmation")
	if _, err := c.parse(f, args); err != nil {
		return err
	}
	in, err := c.setup().installer()
	if err != nil {
		return err
	}
	if *removeOlder {
		return c.removeOlder(in, *yes, *dryRun)
	}
	if reason := in.Layout.Unstable(); reason != "" {
		return fail(exitUnavailable, "%s", reason)
	}
	home := in.Paths.Home
	target := *dir
	if target == "" {
		target = linkDirectory(home)
	}
	if !filepath.IsAbs(target) {
		return fail(exitUsage, "--dir must be an absolute path")
	}
	res := linkResult{Link: filepath.Join(target, "lazybox"), Target: in.Layout.CLI(), DryRun: *dryRun}
	if info, err := os.Lstat(res.Link); err == nil {
		if !ourCLI(res.Link, in.Layout.CLI()) && !*force {
			kind := "file"
			if info.Mode()&os.ModeSymlink != 0 {
				kind = "link"
			}
			if resolved, err := filepath.EvalSymlinks(res.Link); err == nil && homebrewPrefix(resolved) != "" {
				return fail(exitFailure, "%s is an older Lazybox, installed by Homebrew: remove it with `brew uninstall --formula lazybox` (or `lazybox link --remove-older`), then link again; or pass --dir to link elsewhere", res.Link)
			}
			return fail(exitFailure, "%s is already a %s that is not this Lazybox's (perhaps an older Lazybox); pass --force to replace it, or --dir to link elsewhere", res.Link, kind)
		}
	}
	if *shell == "" {
		login := c.getenv("SHELL")
		if login == "" {
			login = installation.DefaultShell()
		}
		*shell = filepath.Base(login)
	}
	var completion string
	if !*noCompletions {
		path, hint := completionFile(*shell, home, c.getenv("XDG_DATA_HOME"))
		if path == "" {
			res.Hints = append(res.Hints, fmt.Sprintf("no completions for shell %q; `lazybox completion zsh|bash|fish` prints a script", *shell))
		} else {
			if completion, err = completionScript(*shell); err != nil {
				return err
			}
			res.Completion = path
			if hint != "" {
				res.Hints = append(res.Hints, "completions: "+hint)
			}
		}
	}
	path, problem := c.personPath(c.ctx, in)
	if problem != "" {
		res.PathProblem = problem
		res.Hints = append(res.Hints, "could not read your login shell's PATH ("+problem+"), so this checked the PATH lazybox was started with")
	}
	res.OnPath = slices.ContainsFunc(filepath.SplitList(path), func(dir string) bool { return dir != "" && filepath.Clean(dir) == filepath.Clean(target) })
	if !res.OnPath {
		line := `export PATH="` + target + `:$PATH"`
		rc := "~/.zshrc"
		switch *shell {
		case "bash":
			rc = "~/.bash_profile"
			if runtime.GOOS == "linux" {
				rc = "~/.bashrc"
			}
		case "fish":
			line, rc = "fish_add_path "+target, "~/.config/fish/config.fish"
		}
		res.Hints = append(res.Hints, fmt.Sprintf("%s is not on your PATH: add `%s` to %s and open a new terminal", target, line, rc))
	}
	if found := shadowedBefore(path, target, in.Layout.CLI()); found != "" {
		s := identifyShadow(c.ctx, found, in.Layout.CLI(), target, res.OnPath)
		res.Shadow = &s
		res.Hints = append(res.Hints, s.Problem+" Fix: "+s.Fix)
	}
	record := readRecord(in.Paths)
	for _, link := range record.Links {
		if filepath.Base(link) == legacyAliasName && exists(link) && ourCLI(link, in.Layout.CLI()) {
			res.Removed = append(res.Removed, link)
		}
	}
	if !*dryRun {
		if err = os.MkdirAll(target, 0o755); err != nil {
			return err
		}
		if err = replaceWithLink(res.Link, in.Layout.CLI()); err != nil {
			return err
		}
		if !slices.Contains(record.Links, res.Link) {
			record.Links = append(record.Links, res.Link)
		}
		// One command: a lazybox-v2 an earlier build linked goes.
		for _, old := range res.Removed {
			if err = os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		record.Links = slices.DeleteFunc(record.Links, func(l string) bool { return slices.Contains(res.Removed, l) })
		if res.Completion != "" {
			if err = os.MkdirAll(filepath.Dir(res.Completion), 0o755); err != nil {
				return err
			}
			if err = os.WriteFile(res.Completion, []byte(completion), 0o644); err != nil {
				return err
			}
			if !slices.Contains(record.Completions, res.Completion) {
				record.Completions = append(record.Completions, res.Completion)
			}
		}
		if err = writeRecord(in.Paths, record); err != nil {
			return err
		}
	}
	if c.json {
		return c.printJSON(res)
	}
	verb := map[bool]string{true: "Would link", false: "Linked"}[*dryRun]
	c.out("%s %s %s → %s\n", c.paint(green, "✓"), verb, res.Link, res.Target)
	for _, old := range res.Removed {
		c.out("%s %s %s: `lazybox` is the one command now\n", c.paint(green, "✓"), map[bool]string{true: "Would remove", false: "Removed"}[*dryRun], old)
	}
	if res.Completion != "" {
		c.out("%s %s %s completions: %s\n", c.paint(green, "✓"), map[bool]string{true: "Would install", false: "Installed"}[*dryRun], *shell, res.Completion)
	}
	for _, h := range res.Hints {
		c.out("  %s %s\n", c.paint(yellow, "!"), h)
	}
	return nil
}

// ---- uninstall ----

type removal struct {
	What   string `json:"what"`
	Path   string `json:"path"`
	Data   bool   `json:"data,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// within reports whether path is folder or inside it.
func within(folder, path string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../") && !filepath.IsAbs(rel)
}

// uninstallPlan lists what `lazybox uninstall` removes, in order. Data (the
// Runner's state, the app's own storage and the logs) is in it only when asked.
func uninstallPlan(in installation.Installer, removeData bool) []removal {
	var plan []removal
	p := in.Paths
	exists := func(path string) bool { _, err := os.Lstat(path); return err == nil }
	if definition := in.Definition(); exists(definition) {
		job := map[string]string{
			installation.ManagerLaunchd:    "its launchd job (" + p.Label + ")",
			installation.ManagerSystemd:    "its systemd user unit (" + p.Unit() + ")",
			installation.ManagerSupervisor: "its supervisor",
		}[in.Manager.Kind()]
		plan = append(plan, removal{What: "Runner service", Path: definition, Detail: "stops the Runner and removes " + job})
	}
	if exists(p.Locator()) {
		plan = append(plan, removal{What: "CLI locator", Path: p.Locator()})
	}
	record := readRecord(p)
	for _, l := range record.Links {
		if exists(l) && ourCLI(l, "") {
			plan = append(plan, removal{What: "CLI link", Path: l})
		}
	}
	for _, f := range record.Completions {
		if exists(f) {
			plan = append(plan, removal{What: "shell completions", Path: f})
		}
	}
	if !removeData {
		return plan
	}
	worktrees := func() string {
		// Workspace folders only: not the store beside them (.lazybox-collections).
		entries, _ := os.ReadDir(p.Worktrees)
		n := 0
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), ".") {
				n++
			}
		}
		if n > 0 {
			return fmt.Sprintf("%d workspace folder(s) with their git worktrees: uncommitted or unpushed work in them is lost", n)
		}
		return ""
	}
	// storage.json may keep the worktrees outside the data folder: they are
	// removed on their own, or they would be left behind, said deleted.
	// A folder is deleted whole only when it holds what Lazybox puts there
	// (its state, its settings, its workspace store): storage.json names
	// folders by hand, and a mistyped one may be anything.
	inside := within(p.Support, p.Worktrees)
	ours := func(folder string, marks ...string) bool {
		for _, mark := range marks {
			if exists(filepath.Join(folder, mark)) {
				return true
			}
		}
		return false
	}
	if exists(p.Support) && ours(p.Support, "state", "runner.config.json") {
		detail := "conversations, subscriptions, settings and Runner state"
		if w := worktrees(); inside && w != "" {
			detail += ", and " + w
		}
		plan = append(plan, removal{What: "Lazybox data", Path: p.Support, Data: true, Detail: detail})
	}
	if !inside && exists(p.Worktrees) && ours(p.Worktrees, ".lazybox-collections") {
		plan = append(plan, removal{What: "workspaces", Path: p.Worktrees, Data: true, Detail: worktrees()})
	}
	if exists(p.Logs) {
		plan = append(plan, removal{What: "logs", Path: p.Logs, Data: true})
	}
	if p.Label == installation.DefaultLabel && p.OS == "darwin" {
		library := filepath.Join(p.Home, "Library")
		for _, dir := range []string{
			filepath.Join(library, "Application Support", installation.AppIdentifier),
			filepath.Join(library, "Caches", installation.AppIdentifier),
			filepath.Join(library, "WebKit", installation.AppIdentifier),
			filepath.Join(library, "Saved Application State", installation.AppIdentifier+".savedState"),
		} {
			if exists(dir) {
				plan = append(plan, removal{What: "app window and view state", Path: dir, Data: true})
			}
		}
	}
	return plan
}

func (c *cli) uninstall(args []string) error {
	f := c.flags("uninstall")
	dryRun := f.Bool("dry-run", false, "list what would be removed, remove nothing")
	removeData := f.Bool("remove-data", false, "also delete conversations, subscriptions, settings, workspaces and logs")
	yes := f.Bool("yes", false, "with --remove-data: do not ask for confirmation")
	if _, err := c.parse(f, args); err != nil {
		return err
	}
	in, err := c.setup().installer()
	if err != nil {
		return err
	}
	plan := uninstallPlan(in, *removeData)
	kept := hosted{}
	if !*dryRun {
		kept = c.liveProcesses(in.Paths.Endpoint())
	}
	app := in.Layout.AppBundle()
	if c.json && *dryRun {
		return c.printJSON(map[string]any{"dryRun": true, "remove": plan, "app": app})
	}
	if len(plan) == 0 {
		c.out("Nothing to remove: no Runner service, links or completions are installed.\n")
	} else if *dryRun || !c.json {
		c.out("%s\n", map[bool]string{true: "Would remove:", false: "Removing:"}[*dryRun])
		for _, r := range plan {
			mark := "-"
			if r.Data {
				mark = c.paint(red, "-")
			}
			c.out("  %s %s %s\n", mark, r.What, c.paint(dim, r.Path))
			if r.Detail != "" {
				c.out("      %s\n", r.Detail)
			}
		}
	}
	if *dryRun {
		if !*removeData {
			c.out("Your conversations, subscriptions and settings are kept; add --remove-data to delete them too.\n")
		}
		return nil
	}
	if *removeData && !*yes && slices.ContainsFunc(plan, func(r removal) bool { return r.Data }) {
		if !c.stdinTTY {
			return fail(exitUsage, "--remove-data deletes your conversations and workspaces; rerun with --yes to confirm, or from a terminal to be asked")
		}
		c.out("This deletes your conversations, subscriptions and workspaces for good. Type %s to continue: ", c.paint(bold, "delete"))
		answer, _ := bufio.NewReader(c.stdin).ReadString('\n')
		if strings.TrimSpace(answer) != "delete" {
			return fail(exitFailure, "nothing was removed")
		}
	}
	var removed []removal
	for _, r := range plan {
		switch r.What {
		case "Runner service":
			if _, err = in.Uninstall(c.ctx); err != nil {
				return fmt.Errorf("could not remove the Runner service: %w", err)
			}
		default:
			if r.Data {
				err = os.RemoveAll(r.Path)
			} else {
				err = os.Remove(r.Path)
				if errors.Is(err, os.ErrNotExist) {
					err = nil
				}
			}
			if err != nil {
				return fmt.Errorf("could not remove %s: %w", r.Path, err)
			}
		}
		removed = append(removed, r)
	}
	if !*removeData {
		_ = writeRecord(in.Paths, linkRecord{})
	}
	if c.json {
		return c.printJSON(map[string]any{"removed": removed, "keptRunning": kept, "app": app})
	}
	c.out("%s Lazybox is uninstalled from this account.\n", c.paint(green, "✓"))
	if kept.total() > 0 && !*removeData {
		c.out("  Still running: %s. Each stops by itself within a day.\n", kept)
	}
	if !*removeData {
		c.out("  Your conversations, subscriptions and settings are kept in %s.\n", in.Paths.Support)
	}
	if app != "" {
		c.out("  To remove the app itself, drag %s to the Trash (or `brew uninstall --cask lazybox`).\n", app)
	} else if in.Paths.OS == "linux" && !strings.HasPrefix(in.Layout.Root, in.Paths.Support+string(filepath.Separator)) {
		c.out("  To remove the release itself, delete %s.\n", in.Layout.Root)
	}
	return nil
}
