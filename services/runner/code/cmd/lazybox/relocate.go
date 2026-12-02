package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/relocate"
)

// relocateVerb is `lazybox relocate --from OLD --to NEW`: it moves an
// environment root and rewrites the records that name it (ENVIRONMENTS.md,
// "Move the environments"; `make relocate` runs it). It talks to no Runner:
// it refuses while one runs on that root.
func relocateVerb(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("relocate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	from := flags.String("from", "", "the environment root as it is now (absolute)")
	to := flags.String("to", "", "where it goes: an absolute path on the same volume that does not exist yet")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *from == "" || *to == "" || flags.NArg() > 0 {
		return errors.New("usage: lazybox relocate --from OLD_ROOT --to NEW_ROOT")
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
		fmt.Fprintf(w, "The root was already at %s; continuing the rewrite.\n", report.To)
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
