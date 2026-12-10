package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/installation"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/relocate"
)

const relocateUsage = "usage: lazybox relocate --from OLD_ROOT --to NEW_ROOT, or lazybox relocate --workspaces FOLDER"

// relocateVerb moves Lazybox's data and rewrites the records that name it.
// It talks to no Runner: it refuses while one runs on what it moves.
//
//   - `lazybox relocate --from OLD --to NEW` moves a Dev and Working
//     environment root (ENVIRONMENTS.md, "Move the environments"; `make
//     relocate` runs it).
//   - `lazybox relocate --workspaces FOLDER` moves the installed app's
//     workspaces to FOLDER/lazybox and saves FOLDER as "workspaces" in
//     storage.json (ENVIRONMENTS.md, "Move the installed app's workspaces").
//     It acts on the release this lazybox belongs to, as `lazybox service`
//     does, since it writes that release's service definition again.
func relocateVerb(ctx context.Context, args []string, stdout, stderr io.Writer, installer func() (installation.Installer, error)) error {
	flags := flag.NewFlagSet("relocate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	from := flags.String("from", "", "the environment root as it is now (absolute)")
	to := flags.String("to", "", "where it goes: an absolute path on the same volume that does not exist yet")
	workspaces := flags.String("workspaces", "", "move the installed app's workspaces to FOLDER/lazybox and save FOLDER as \"workspaces\" in storage.json (absolute, same volume)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return errors.New(relocateUsage)
	}
	if *workspaces != "" {
		if *from != "" || *to != "" {
			return errors.New("--workspaces moves the installed app's workspaces from where its Runner keeps them: it takes no --from or --to. " + relocateUsage)
		}
		in, err := installer()
		if err != nil {
			return err
		}
		report, err := relocate.Workspaces(ctx, relocate.WorkspacesOptions{Installer: in, Workspaces: *workspaces})
		printRelocation(stdout, report)
		if err == nil && !report.AlreadyDone {
			fmt.Fprintf(stdout, "The installed app's workspaces are in %s. Open Lazybox: its Runner starts there.\n", report.To)
		}
		return err
	}
	if *from == "" || *to == "" {
		return errors.New(relocateUsage)
	}
	report, err := relocate.Run(ctx, relocate.Options{From: *from, To: *to})
	printRelocation(stdout, report)
	return err
}

func printRelocation(w io.Writer, report relocate.Report) {
	if report.AlreadyDone {
		fmt.Fprintf(w, "Already relocated: %s is at %s and its records were rewritten by an earlier run. Nothing was changed.\n", report.From, report.To)
		return
	}
	if len(report.Done) == 0 {
		return
	}
	if report.Resumed {
		fmt.Fprintf(w, "Continuing an earlier run that stopped after moving %s to %s.\n", report.From, report.To)
	}
	fmt.Fprintln(w, "Done:")
	for _, line := range report.Done {
		fmt.Fprintln(w, "  "+line)
	}
	if len(report.Problems) > 0 {
		fmt.Fprintln(w, "Needs your attention:")
		for _, line := range report.Problems {
			fmt.Fprintln(w, "  "+line)
		}
	}
	fmt.Fprintln(w, "Left as it was (history the Runner shows and does not open again):")
	for _, line := range relocate.Untouched {
		fmt.Fprintln(w, "  "+line)
	}
}
