package main

import (
	"fmt"
	"io"
	"strings"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func replaceEvidence(body, evidence string) (string, error) {
	const begin = "<!-- lazybox-evidence:start -->"
	const end = "<!-- lazybox-evidence:end -->"
	if !strings.Contains(body, begin) && !strings.Contains(body, end) {
		if body == "" {
			return evidence, nil
		}
		return body + "\n\n" + evidence, nil
	}
	before, rest, _ := strings.Cut(body, begin)
	_, after, ok := strings.Cut(rest, end)
	if !ok || strings.Count(body, begin) != 1 || strings.Count(body, end) != 1 {
		return "", fmt.Errorf("ambiguous Lazybox evidence markers; check the PR description before refreshing")
	}
	return before + evidence + after, nil
}

func (c *cli) prEvidence(args []string) error {
	f := c.flags("pr-evidence")
	session := f.String("session", c.getenv("LAZYBOX_V2_SESSION_ID"), "source execution")
	update := f.Bool("update-body", false, "read the existing description from stdin and replace its generated block")
	rest, err := c.parse(f, args)
	if err != nil {
		return err
	}
	if len(rest) != 0 || *session == "" {
		return fail(exitUsage, "pr-evidence needs a source session (automatic inside an agent)")
	}
	cl, err := c.dial()
	if err != nil {
		return err
	}
	data, err := got(cl.GetPullRequestEvidence(c.ctx, connect.NewRequest(&pb.SessionRequest{SessionId: *session})))
	if err != nil {
		return err
	}
	body := data.Markdown
	if *update {
		input, err := io.ReadAll(c.stdin)
		if err != nil {
			return err
		}
		body, err = replaceEvidence(string(input), body)
		if err != nil {
			return err
		}
	}
	_, err = io.WriteString(c.stdout, body)
	return err
}
