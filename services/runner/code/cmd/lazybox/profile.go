package main

import (
	"fmt"
	"strings"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

const profileUsage = `usage:
  lazybox profile propose --field background|expertise|strengths|growing|communication --text "…" [--level new|working|expert] --quote "the person's own words" [--reason "…"]`

// profile is the person's profile as an agent reaches it (ABOUT_YOU.md): it
// proposes an entry, and the person adds or dismisses it in Settings.
func (c *cli) profile(args []string) error {
	if c.subcommandHelp(args, profileUsage) {
		return nil
	}
	if args[0] != "propose" {
		fmt.Fprintln(c.stderr, profileUsage)
		return fail(exitUsage, "unknown profile command %q", args[0])
	}
	f := c.flags("profile")
	field := f.String("field", "", "background, expertise, strengths, growing or communication")
	text := f.String("text", "", "the entry, one line; for expertise, the area")
	level := f.String("level", "", "for expertise: new, working or expert")
	quote := f.String("quote", "", "the person's own words from a message they sent in this conversation, verbatim")
	reason := f.String("reason", "", "why it would help agents work with them")
	positional, err := c.parse(f, args[1:])
	if err != nil {
		return err
	}
	if len(positional) != 0 || strings.TrimSpace(*field) == "" || strings.TrimSpace(*text) == "" || strings.TrimSpace(*quote) == "" {
		return fail(exitUsage, "%s", profileUsage)
	}
	session := c.getenv("LAZYBOX_V2_SESSION_ID")
	if session == "" {
		return fail(exitUsage, "profile propose is for agents: run it from a Lazybox conversation. To edit your own profile, use Settings → Agents & workspaces → About you")
	}
	cl, err := c.dial()
	if err != nil {
		return err
	}
	p, err := got(cl.ProposeAboutYou(c.ctx, connect.NewRequest(&pb.ProposeAboutYouRequest{SessionId: session, Field: *field, Text: *text, Level: *level, Evidence: *quote, Reason: *reason})))
	if err != nil {
		return err
	}
	if c.json {
		return c.printProtoJSON(p)
	}
	c.out("Proposed for the person's profile (%s). It is not part of their profile: they add or dismiss it on the card now in this conversation (or in Settings → Agents & workspaces → About you). Carry on with your work, and do not act as if it were accepted.\n", p.Id)
	return nil
}
