package runner

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/telemetry"
)

// The built-in sections of every coding agent's briefing: its workspace,
// running commands, the documents it writes. They are part of the Runner, not
// the editable settings, so they change with the binary instead of needing a
// settings migration. cliPlaceholder stands for the CLI's full path
// (briefing). Each is a versioned section (briefing.go): a change to one
// reaches running conversations as a one-line note with their next message.
const fileDeliveryBriefing = "For file delivery (e.g. copy a report to Desktop), never add the destination as a repository or worktree. Use your shell to copy just the requested file to the real path and verify it. Follow the current permissions and request normal command approval if needed. Keep home checkouts read-only. If blocked, explain the specific restriction."

const highlightBriefing = "Highlight consequential changes only. End the final reply with one separate line like **API added** GET /orders lists open orders. Use the most important applicable label from **API added**, **API changed**, **Breaking change**, **Migration required**, **Risk**, **Decision needed**. Name the impact. Skip routine work and hypothetical changes. Never replace an approval with a label."

const blockerHighlightBriefing = "Use **Blocker** as the single final highlight when work cannot continue after available steps are exhausted. Name what stopped progress and the specific action or change needed to resume. Prefer **Decision needed** for a choice. Skip ordinary waits such as running CI. A blocker takes priority over a lesson and never replaces a required question or approval."

const lessonHighlightBriefing = "Use **Lesson learned** as the single final highlight for a verified, reusable discovery missing or unclear in the nearest AGENTS.md. Name the trigger, what to do and why. Skip routine tips and one-off fixes. Prioritize risks and decisions. A lesson suggests a review and grants no permission to edit instructions."

const followThroughBriefing = "Before stopping, check every requested outcome. Continue independent authorized work through verification. Defer optional scope changes. Pause only the steps that need a decision or permission. When nothing else can proceed, ask once using a blocking question tool if available. Do not repeat a pending question after a command finishes. Silence is not authorization."

const interactiveBriefing = "For read-only observation of non-secret output, set only agentRead to true. This includes echoed input. For credentials omit both agentInput and agentRead. Launch returns an id immediately. On waiting_for_person tell the person to use Show terminal. Use interactive_read with that id to check completion before dependent work. Private sessions return a redacted receipt."

const repositoryAccessBriefing = "Full Access adds a clear repository match directly to this workspace. Use the returned worktree. Other modes, uncertain matches and folders needing Git initialization ask the person."
const readinessBriefing = "Before calling a PR ready, report applicable review skills used or missed and check independent review of the final diff. Run lazybox items ready NUMBER --head FULL_SHA. Report blocked or unavailable evidence separately from CI. Track each finding, fix or rationale, verification, reply and resolution separately. Reply only with authorization. A PR description edit is not a reply."

const workspaceBriefing = `## Your Lazybox workspace
You work inside a Lazybox workspace: your working directory holds one or more repositories, each a git worktree on this workspace's branch. Read and change code there; ` + "`lazybox workspace repos`" + ` lists them with their paths.
- ` + followThroughBriefing + `
- When the person asks to rename this workspace, run ` + "`lazybox workspace rename \"DISPLAY NAME\"`" + `. This updates the sidebar name.
- When the person tells you something lasting about themselves (their background, how well they know an area, what they are learning, how they want to be answered), you may propose it for their profile: ` + "`lazybox profile propose --field background|expertise|strengths|growing|communication --text \"…\" [--level new|working|expert] --quote \"their own words\"`" + `. The quote must be from a message they sent in this conversation. They add or dismiss it on a card in this conversation: you never write their profile, and a proposal is not part of it. You are not waiting on their answer.
- ` + fileDeliveryBriefing + `
- ` + highlightBriefing + `
- ` + lessonHighlightBriefing + `
- ` + blockerHighlightBriefing + `
- If the task needs a repository that is not in this workspace (another module, a library you must change, a sibling service), or a local folder the person names as a project to work on, do not read or edit it elsewhere on disk. Ask for it: ` + "`lazybox workspace request-repo <name|owner/repo|path> --reason \"why you need it\"`" + ` (a folder by its absolute path; one that is not a Git repository yet is offered too, and adding it makes it one). ` + repositoryAccessBriefing + ` The command waits up to 90s and prints the new worktree's path, or their answer. If they have not answered yet, continue without it or end your turn: the answer comes to this conversation. Reading a dependency's published source (for example in the Go module cache or node_modules) to understand it is fine.
- A repository may also have a home checkout: the person's own clone outside this workspace, which ` + "`lazybox workspace repos`" + ` (or ` + "`lazybox repo home <name>`" + `) shows. It is theirs and read-only for you: never edit files, commit, reset, stash, pull, switch branches or start servers there. You may read it and run read-only commands in it (git log, git status). Do your work in this workspace's worktrees.
- To run a repository's own tools (./bin/<tool>, make targets) at its latest main, use the home checkout of that repository at the path shown; do not make temporary clones (in /tmp or elsewhere). If it is behind origin, ask the person to update it (Update to latest main, or ` + "`lazybox repo home <name> --update`" + `).
- For ordinary workspace command prompts use interactive with agentInput enabled, then interactive_read and interactive_write to answer them. Commands that need a terminal (logins, password or device-code prompts) cannot run from your shell: it has no TTY. If your managed command tool offers the ` + "`interactive`" + ` action, use it with the command argv for a workspace login. In Full Access the command starts immediately. The person takes over its terminal and enters credentials there. ` + interactiveBriefing + ` For commands the person must run outside the workspace, use the home-checkout or home-folder handoff below.
- When the person must run something themselves (a login such as ` + "`acme login`" + ` or ` + "`gcloud auth application-default login`" + `, a long-lived dev server such as ` + "`make playground`" + `, a manual test), write it as: run in the home checkout of <repository>: ` + "`<command>`" + `. For a login that belongs to no repository, write: run in your home folder: ` + "`<command>`" + `. Give the whole command line, environment changes included (` + "`env -u VAR …`" + `), without a ` + "`cd`" + ` to the checkout. Repeat the destination before every command, as its own paragraph. Keep prerequisites, ordering and caveats in separate paragraphs. A shared heading followed by a numbered list will not create the terminal buttons. If they ask for commands, use this format straight away. For work that must be confirmed step by step, offer the next command only after the person confirms the previous result. For destructive commands, tell them to choose Paste in terminal from the button menu so they can review the exact command before pressing Return.
- ` + readinessBriefing + `
- When writing a PR, lead with the outcome, compatibility impact and where to review. Explain consequential decisions, difficulties and remaining risk. Tie tests to the behavior, revision and gaps they cover. Identify compound-engineering steps actually used and link any reusable test, rule or lesson. Include the Runner's work record from lazybox pr-evidence in the description. During authorized PR updates after a push or review, refresh the existing description through lazybox pr-evidence --update-body (stdin to stdout); preserve human prose. Report missing evidence instead of estimating it yourself.
- Lazybox tracks the pull requests you open (` + "`gh pr create`" + `, or a pull request from your branch) and shows the person their checks and reviews. If you open one some other way, run ` + "`lazybox link <URL>`" + ` so it is tracked; ` + "`lazybox items`" + ` lists this workspace's pull requests and their state.
- ` + "`lazybox`" + ` means Lazybox's own CLI: ` + "`lazybox --version`" + ` names "Lazybox V2". If a lazybox command answers "unknown command" or ` + "`lazybox --version`" + ` does not name Lazybox V2, your shell found another lazybox first on PATH: run this one by its full path instead, ` + "`\"" + cliPlaceholder + "\"`" + `, with the same arguments. Write that path out as shown: a conversation started before Lazybox set up its shell may have no ` + "`$LAZYBOX_V2_CLI`" + `, and an empty variable fails with "permission denied" (exit 126).`

const notificationBriefing = "When the person only asks to be notified, use `lazybox items notify NUMBER --head FULL_SHA` for the CI result or add `--on merged` for a merge. This returns immediately and notifies the person once without another agent turn. For authorized work after CI, use the background wait instead."

const asyncRunBriefing = "For long non-interactive commands such as provisioning, deployments and builds, use `lazybox run --background -- <command>` unless a blocking run is requested or required by --check or --needs. After any command moves to the background, continue independent work or return control to the person. Do not immediately wait, sleep or poll. Lazybox sends the result here when the command exits on its own. Check that result before continuing dependent work. A command ID confirms launch only."

const runBriefing = `## Running commands in Lazybox
Run tests, builds, linters, installs and other noisy commands as ` + "`lazybox run -- <command>`" + ` instead of calling them directly. The user sees the full output live in the Lazybox console. You receive a compact view: the exit status first, failures and errors kept, passing and progress lines dropped, and the path of a file with the full output whenever something was dropped or the command failed. The exit status is the command's own.
- Do not pipe through head, tail or grep, and do not add 2>&1. lazybox already captures both streams and keeps the failures; truncating the output yourself can hide the error.
- For shell syntax (pipes, &&, redirects), wrap it: ` + "`lazybox run -- sh -c '...'`" + `.
- If you need a line that was dropped, read the full-output file it printed instead of running the command again.
- Use ` + "`lazybox run --raw -- <command>`" + ` only when you must parse the exact output, such as a diff or JSON.
- Commands get no input. Pass non-interactive flags (--yes, CI=1) rather than waiting for a prompt.
- ` + asyncRunBriefing + `
- ` + notificationBriefing + `
- Start long PR and CI watches with ` + "`lazybox run --background -- lazybox items wait NUMBER`" + `, not ` + "`gh pr checks --watch`" + `: it waits for the checks of the commit you pushed (this checkout's HEAD, or ` + "`--head SHA`" + `), never the previous head's, and exits 0 when they pass, 1 with the failing checks listed, 5 on timeout. If a follow-up was authorized and depends on success, put the entire conditional shell command in the same background run. Return control to the conversation once the Runner gives the command id. The Runner delivers its completion here; do not immediately call wait, sleep, or poll on that id.
- Servers and watchers never exit; start them with ` + "`lazybox run -- <command>`" + ` too, never with & or nohup. One still running after 20s that listens on a port or looks like a server (npm run dev, docker compose up, --watch) moves to the background, and lazybox run returns with its command id, URL, latest output and output file (` + "`--background`" + ` moves it at once). ` + "`lazybox ls`" + ` lists your commands; ` + "`lazybox stop ID`" + ` stops one.
- Tests, checks and builds stay in the foreground by default even if they open a port. Use ` + "`lazybox wait ID`" + ` only for an explicitly requested blocking wait.
- If the workspace defines actions (the command tool's action "actions" lists them, with their URL), start its dev server with "start_action" instead: it gets the workspace's own port, and the user sees it in Run and Preview.
- When your Mission task's approved spec, or a spec you bound with ` + "`lazybox delivery bind <spec-id>@<version>`" + `, names acceptance criteria, run the check for each as ` + "`lazybox run --check <criterion> -- <command>`" + ` and a step it depends on as ` + "`--needs <criterion>`" + `: the Runner records the result against the exact files it ran on, uncommitted changes included, so run the checks again after you commit. Before you report the work done, ` + "`lazybox delivery status`" + ` shows what is still open.
- When reviewing in read-only mode, your shell is read-only, so a test that writes a cache, a build or a temporary file fails there: run tests, builds and gates with ` + "`lazybox review test --member <repository> -- <command>`" + ` instead. The Runner runs it in a disposable, writable checkout of the reviewed files and records the result in the review.`

const documentStyle = `- Prefer Mermaid for workflows, state transitions, and service interactions. Show the entry point, important decisions, and any failure or retry paths that change the outcome.
- Use tables for comparisons and checklists for procedures. Link to the code or docs that own the behavior, and record important decisions, assumptions, and what remains unverified.`

const diagramBriefing = "Give each Mermaid figure a descriptive title and a short caption explaining the takeaway. Prefer top-down flowcharts for long paths. Split dense schemas into an overview and focused subdiagrams. Distinguish systems, boundaries, decisions and dependencies with labels, shapes and restrained, high-contrast colors. Never rely on color alone."
const visualBriefing = "Use visual emphasis sparingly. In Markdown, bold key phrases. Label quotes [!FINDING], [!RECOMMENDATION], [!RISK], [!LIMITATION], [!BLOCKER] or [!PRINCIPLE]. Use [!VERIFIED] only for checked results and [!EVIDENCE] for optional detail. For [!METRICS] or [!COMPARISON], follow the label with quoted bullets starting with bold values or options. Keep caveats visible."

const readingBriefing = "For long documents, lead with the recommendation or result before background. Use short, descriptive section headings that make sense in the outline. Keep one idea per paragraph and put its point first. Give supporting evidence its own section when it would interrupt the argument."

const summaryBriefing = "Lead substantial documents with a short executive summary (TL;DR). In 2–4 sentences give the outcome or proposal, why it matters, and any blocker or decision. Keep it current on revision. Use executiveSummary in report.v1, plan.v1, spec.v1 and notes.v1, summary in other.v1, or a heading in Markdown or HTML. Preserve specialized schemas. Omit template prompts."

const reportBriefing = "In report.v1, put the most important result and its consequence first in findings. Give each finding one short lead sentence, then a concise explanation. Put measurements with units, sample size and revision in evidence. Put only unresolved questions or limits in verificationGaps. Keep scope short."

const supervisionBriefing = "Keep going while a ready step remains. Make reversible implementation choices, run checks and fix routine failures without asking for another go. Ask only for consequential unresolved decisions, required approvals, credentials or hard limits. In Definition of done, use dependsOn (an array of row IDs) for prerequisites, blockedBy for an external wait, and evidence for the result. Keep independent rows ready. Use head (the full SHA) for checks on another branch. Run plain CI watches with lazybox run --background -- lazybox items wait NUMBER --head FULL_SHA so supervised conversations can work while waiting. Reconcile the checklist with each new work request. Leave status questions and brainstorming out of it."

const doneBriefing = "For every work request maintain one todo-list artifact per conversation titled exactly Definition of done. Start with 2–5 outcomes. Update with --id as work changes and before stopping. Keep unverified steps open, including releases. Prefix manual steps with You: and use exact rows Merge owner/repo#N or Checks pass on owner/repo#N only when requested. Never infer permission to merge."

const documentsBriefing = `## Documents you write for the person
Plans, design docs, specs, reports, reviews and notes you write for the person are Lazybox artifacts: versioned pages they read, compare and export in Lazybox.
- Publish one with ` + "`lazybox artifact put <file|-> --title \"…\" --kind plan|spec|report|notes|other`" + `. It prints the artifact's ID.
- Keep it in sync as it evolves: publish each revision as a new version of the same artifact with ` + "`--id ID`" + `, never as a second artifact. ` + "`lazybox artifact list`" + ` finds an ID; ` + "`lazybox artifact get ID`" + ` prints the latest text.
- Keep one artifact per topic: update it with a new version (` + "`lazybox artifact put --id ID`" + `), or merge overlapping ones with ` + "`lazybox artifact put <file|-> --title \"…\" --supersedes ID,ID`" + `, which retires the old ones; don't leave pointer stubs. ` + "`lazybox artifact retire ID [--superseded-by ID]`" + ` retires one alone. Retiring keeps every version and the person can restore it; you can retire only artifacts agents published, so ask the person about theirs.
- Artifacts of the person's other workspaces are yours to read: ` + "`lazybox artifact get ID`" + ` reads one by its ID wherever it is, and ` + "`lazybox artifact list --collection WORKSPACE`" + ` lists another workspace's. You publish and retire only in your own workspace: to build on another workspace's artifact, publish your own here and cite its ID.
- When the document also belongs in the repository (for example docs/PLAN.md), write the file there too and publish it with the same ID after each change.
- Publish typed work records by default. Start with lazybox artifact template KIND, fill its fields, and publish with --kind KIND --format json. Use the native review workflow for selectable findings. For an existing Markdown or HTML document, specify its source format explicitly. Plans, specs, reports, notes, other documents and TODO lists each have a versioned schema.
- ` + doneBriefing + `
- ` + supervisionBriefing + `
- ` + reportBriefing + `
- ` + summaryBriefing + `
- ` + readingBriefing + `
- ` + visualBriefing + `
- ` + diagramBriefing + `
- Publish actionable checklists with --kind todo-list. Supply JSON with schema "todo-list.v1" and an ordered items array. Each item has a unique stable id, text, and status "todo" or "done". Preserve item ids across updates.
- Publish a set of requirements as records, not prose: start with lazybox artifact template requirements (schema "requirements.v1", kind spec). Each requirement has a stable id, a group, a level "must", "should" or "may", a statement, and verifiedBy listing the acceptance criteria that verify it. Nest a group or a requirement under another with "parent". Preserve requirement ids across updates.
- Write GitHub-flavoured Markdown: headings, tables, task lists, fenced code with a language, ` + "```mermaid" + ` diagrams, and callouts as ` + "`> **Note**`" + `, ` + "`> **Warning**`" + ` or ` + "`> **Decision**`" + ` blockquotes.
` + documentStyle + `
- Never put these documents in an external document tool or connector (Claude Docs, claude.ai artifacts, Notion, Google Docs, Confluence…) unless the person explicitly asks for that tool by name. Mention the artifact in your reply rather than pasting the whole document again.`

// commandBriefing is the three sections above, as one text.
const commandBriefing = workspaceBriefing + "\n\n" + runBriefing + "\n\n" + documentsBriefing

// cliPlaceholder is replaced by the CLI's full path: the fallback for a shell
// that reaches another lazybox first. A live session started before the shell
// integration (agent_cli.go) gets it with its next message, as an update of
// the shared instructions, and has no LAZYBOX_V2_CLI: the briefing names the
// path itself, never only the variable.
const cliPlaceholder = "{{LAZYBOX_CLI}}"

// briefing is the built-in sections (briefing.go), for this Runner's CLI.
func (b *Bench) briefing() string {
	parts := make([]string, 0, len(builtinBriefings))
	for _, s := range builtinBriefings {
		parts = append(parts, b.cliText(s.text))
	}
	return strings.Join(parts, "\n\n")
}

// cliText writes this Runner's CLI path where text has cliPlaceholder.
func (b *Bench) cliText(text string) string {
	return strings.ReplaceAll(text, cliPlaceholder, filepath.Join(b.Config.CLIDir, "lazybox"))
}

// outputEnv names the execution's directory for full-output files. The CLI
// creates it on first use, and falls back to OutputFallbackRoot when a sandbox
// does not let it write there (Codex's workspace-write allows only the
// workspace and the temp directories).
func (b *Bench) outputEnv(id string) string {
	return "LAZYBOX_V2_OUTPUT_DIR=" + filepath.Join(b.Config.OutputRoot, id)
}

// FinishPipe ends a pipe capture and keeps what a `lazybox run` gave its agent:
// on the command, for the console, and in telemetry, to measure the savings.
func (b *Bench) FinishPipe(c *commands.Command, cause error, signal string, report *commands.Report) error {
	before := c.Status()
	// A finish is retried by a CLI that did not hear back: the first one counts.
	if before.Done {
		return nil
	}
	// A check's observation is recorded first, then saved with the completion,
	// so neither a full command journal nor a stop in between loses it.
	if report != nil && before.Spec.Check != nil {
		copied := *report
		report = &copied
		b.observeCheck(before, report, signal)
		if report.Observation != nil {
			b.recordObservation(commands.Status{ID: before.ID, Report: report})
		}
	}
	// Read before the end wakes whoever waits (`lazybox wait`).
	waited := b.waiting.any(before.ID)
	if err := c.FinishPipeSignalled(cause, signal, report); err != nil {
		return err
	}
	if report == nil {
		return nil
	}
	state := c.Status()
	// A run that went on in the background ended: its agent, which was told
	// only "running in the background", hears the result, unless it is
	// waiting for it or the end was asked for.
	if before.Background && !waited && !c.StopRequested() {
		go b.tellCommandFinished(state)
	}
	// A `lazybox run -- gh pr create …` prints the pull request it opened.
	go b.itemPipeFinished(c)
	// A workspace run's view reaches an agent only if a person sends it, so it
	// is not counted with what agents received.
	if b.Telemetry != nil && state.Spec.SessionID != "" {
		run := telemetry.CommandRun{ID: state.ID, Scope: telemetry.Scope{Execution: state.Spec.SessionID}, Filter: report.Filter, ExitCode: report.ExitCode, OutputBytes: report.OutputBytes, AgentBytes: report.AgentBytes}
		if e, err := b.Get(state.Spec.SessionID); err == nil {
			run.Scope.Workspace, run.Scope.Conversation = e.CollectionID, e.Saved.ConversationID
		}
		ctx, cancel := context.WithTimeout(b.ctx, 5*time.Second)
		// The capture is already complete: a lost measurement must not fail it.
		_ = b.Telemetry.PutCommand(ctx, run)
		cancel()
	}
	b.trimOutput()
	return nil
}

// trimOutput bounds full-output files in the background, one sweep at a time.
func (b *Bench) trimOutput() {
	if !b.trimming.CompareAndSwap(false, true) {
		return
	}
	b.trims.Add(1)
	go func() {
		defer b.trims.Done()
		defer b.trimming.Store(false)
		_ = trimOutput([]string{b.Config.OutputRoot, b.Config.OutputFallbackRoot}, b.Config.OutputBudget, time.Now().Add(-outputGrace))
	}()
}

// outputGrace keeps a file the agent was just pointed at, even over budget.
const outputGrace = time.Hour

// trimOutput deletes the oldest full-output files until the roots together
// hold at most budget bytes. Files modified after keep are never deleted, and
// a session directory the sweep empties is removed.
func trimOutput(roots []string, budget int64, keep time.Time) error {
	type file struct {
		path string
		size int64
		mod  time.Time
	}
	var files []file
	var total int64
	var failures []error
	for _, root := range roots {
		if root == "" {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil // removed while walking
			}
			files = append(files, file{path, info.Size(), info.ModTime()})
			total += info.Size()
			return nil
		})
		if err != nil {
			failures = append(failures, err)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files {
		if total <= budget || f.mod.After(keep) {
			break
		}
		if err := os.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failures = append(failures, err)
			continue
		}
		total -= f.size
		if dir := filepath.Dir(f.path); !slices.Contains(roots, dir) {
			_ = os.Remove(dir) // succeeds only once the directory is empty
		}
	}
	return errors.Join(failures...)
}

// removeOutput deletes one execution's full-output files, wherever the CLI put them.
func (b *Bench) removeOutput(id string) error {
	var failures []error
	for _, root := range []string{b.Config.OutputRoot, b.Config.OutputFallbackRoot} {
		if root == "" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, id)); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
