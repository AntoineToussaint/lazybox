package main

import (
	"io"
	"strings"
)

// agentsCaller is the execution the verb runs as: the agent's own, or --session.
func (c *cli) agentsCaller(flagged string) (string, error) {
	if flagged != "" {
		return flagged, nil
	}
	if session := c.getenv("LAZYBOX_V2_SESSION_ID"); session != "" {
		return session, nil
	}
	return "", fail(exitUsage, "this runs inside an agent's conversation (or pass --session SESSION from your own terminal); the Missions panel shows every agent tree")
}

// text reads a message argument, or stdin for "-", bounded like the Runner.
func (c *cli) text(args []string) (string, error) {
	text := strings.Join(args, " ")
	if text == "-" || (text == "" && !c.stdinTTY) {
		data, err := io.ReadAll(io.LimitReader(c.stdin, 4<<10+1))
		if err != nil {
			return "", err
		}
		text = string(data)
	}
	return strings.TrimSpace(text), nil
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
