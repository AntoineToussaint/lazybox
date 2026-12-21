package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// Inside an agent, `lazybox ls` and `lazybox stop` are about the agent's own
// commands: the servers and watchers its `lazybox run` moved to the
// background, and anything else it runs. Its credential lists and stops only
// those (transport/auth.go); the conversation catalog is the person's.

// agentSession is the execution this CLI runs in as an agent, when the
// Runner it reached holds that agent's scoped credential.
func (c *cli) agentSession(cl *client) string {
	if cl == nil || !cl.target.Scoped {
		return ""
	}
	return c.getenv("LAZYBOX_V2_SESSION_ID")
}

type jsonCommand struct {
	Queued     string   `json:"queued,omitempty"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	State      string   `json:"state"`
	Background bool     `json:"background,omitempty"`
	Ports      []uint32 `json:"ports,omitempty"`
	URLs       []string `json:"urls,omitempty"`
	ExitCode   *int32   `json:"exitCode,omitempty"`
	Signal     string   `json:"signal,omitempty"`
	StartedAt  string   `json:"startedAt,omitempty"`
	OutputPath string   `json:"outputPath,omitempty"`
	// Delivery is what a --check or --needs run recorded, or why it did not.
	Delivery string `json:"delivery,omitempty"`
}

// agentLs lists the agent's own commands: running ones first, then the most
// recent that ended.
func (c *cli) agentLs(cl *client, session string) error {
	list, err := got(cl.ListCommands(c.ctx, connect.NewRequest(&pb.ListCommandsRequest{SessionId: session})))
	if err != nil {
		return err
	}
	commands := list.Commands
	slices.SortStableFunc(commands, func(a, b *pb.CommandStatus) int {
		if a.Done != b.Done {
			if a.Done {
				return 1
			}
			return -1
		}
		return int(b.StartedAtUnixMillis - a.StartedAtUnixMillis)
	})
	running := 0
	for _, cmd := range commands {
		if !cmd.Done {
			running++
		}
	}
	if len(commands) > running+5 {
		commands = commands[:running+5]
	}
	rows := make([]jsonCommand, len(commands))
	for i, cmd := range commands {
		rows[i] = describeCommand(cmd)
	}
	if c.json {
		return c.printJSON(map[string]any{"session": session, "commands": rows})
	}
	if len(rows) == 0 {
		c.out("No commands in this conversation yet. Servers and watchers you start with `lazybox run -- …` show here while they run.\n")
		return nil
	}
	c.out("%s\n", c.paint(bold, "Your commands in this conversation"))
	now := c.now()
	for _, r := range rows {
		icon, colour, detail := "✓", green, ""
		switch r.State {
		case "queued":
			icon, colour, detail = "◌", yellow, "queued · "+r.Queued
		case "background":
			icon, colour, detail = "●", cyan, "in the background"
		case "running":
			icon, colour, detail = "●", yellow, "running"
		case "stopped":
			icon, colour, detail = "■", dim, "stopped"
			if r.Signal != "" {
				detail += " (" + r.Signal + ")"
			}
		case "failed":
			icon, colour = "✗", red
			detail = "failed"
			if r.ExitCode != nil {
				detail = fmt.Sprintf("exit %d", *r.ExitCode)
			}
		default:
			detail = "exit 0"
			if r.ExitCode != nil {
				detail = fmt.Sprintf("exit %d", *r.ExitCode)
			}
		}
		if r.State == "background" || r.State == "running" {
			if at, err := time.Parse(time.RFC3339, r.StartedAt); err == nil {
				detail += " · " + now.Sub(at).Round(time.Second).String()
			}
			if len(r.URLs) > 0 {
				detail += " · " + strings.Join(r.URLs, ", ")
			}
		}
		c.out("  %s %s  %-40s %s\n", c.paint(colour, icon), r.ID, oneLine(r.Title, 40), c.paint(dim, detail))
		if r.Delivery != "" {
			c.out("      %s\n", c.paint(dim, r.Delivery))
		}
	}
	if running > 0 {
		c.out("%s\n", c.paint(dim, "Stop one: lazybox stop ID"))
	}
	return nil
}

func describeCommand(cmd *pb.CommandStatus) jsonCommand {
	r := jsonCommand{ID: cmd.Id, Title: cmd.Title, Background: cmd.Background, Ports: cmd.Ports, Signal: cmd.Signal, ExitCode: cmd.ExitCode, Delivery: cmd.Delivery}
	if cmd.Report != nil {
		r.OutputPath = cmd.Report.OutputPath
		if r.ExitCode == nil && cmd.Done && cmd.Report.Filter != "" {
			code := cmd.Report.ExitCode
			r.ExitCode = &code
		}
	}
	if cmd.StartedAtUnixMillis > 0 {
		r.StartedAt = time.UnixMilli(cmd.StartedAtUnixMillis).UTC().Format(time.RFC3339)
	}
	for _, p := range cmd.Ports {
		r.URLs = append(r.URLs, fmt.Sprintf("http://localhost:%d", p))
	}
	switch {
	case !cmd.Done && cmd.Queued != "":
		r.State = "queued"
		r.Queued = cmd.Queued
	case !cmd.Done && cmd.Background:
		r.State = "background"
	case !cmd.Done:
		r.State = "running"
	case cmd.Signal != "":
		r.State = "stopped"
	case r.ExitCode != nil && *r.ExitCode != 0, cmd.CaptureError != "":
		r.State = "failed"
	default:
		r.State = "succeeded"
	}
	return r
}

// agentStop stops one of the agent's own commands.
func (c *cli) agentStop(cl *client, id string) error {
	status, err := cl.CancelCommand(c.ctx, connect.NewRequest(&pb.CommandRequest{CommandId: id}))
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeNotFound, connect.CodePermissionDenied:
			return fail(exitNotFound, "no command %q in this conversation (lazybox ls lists yours)", id)
		}
		return cl.explain(err)
	}
	if c.json {
		return c.printJSON(map[string]any{"command": status.Msg.Id, "stopping": !status.Msg.Done})
	}
	if status.Msg.Done {
		c.out("Command %s (%s) had already ended.\n", status.Msg.Id, status.Msg.Title)
		return nil
	}
	c.out("Stopping command %s (%s): SIGTERM now, SIGKILL after 5s if it is still running.\n", status.Msg.Id, status.Msg.Title)
	return nil
}

// waitCommand blocks until a command ends and prints what `lazybox run` would
// have printed had it waited: the compact view of a run that went on in the
// background, else the outcome and where the output is. It exits with the
// command's own status, or 5 when the command still runs after timeout. A
// Runner that restarts meanwhile is asked again.
func (c *cli) waitCommand(cl *client, id string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(c.ctx, timeout)
	defer cancel()
	var status *pb.CommandStatus
	for status == nil {
		r, err := cl.WaitCommand(ctx, connect.NewRequest(&pb.CommandRequest{CommandId: id}))
		switch {
		case err == nil:
			status = r.Msg
		case ctx.Err() != nil:
			return fail(exitTimeout, "command %s is still running after %s (lazybox stop %s stops it)", id, timeout, id)
		case connect.CodeOf(err) == connect.CodeNotFound, connect.CodeOf(err) == connect.CodePermissionDenied:
			return fail(exitNotFound, "no command %q (lazybox ls lists yours)", id)
		case connect.CodeOf(err) == connect.CodeUnavailable, connect.CodeOf(err) == connect.CodeDeadlineExceeded, connect.CodeOf(err) == connect.CodeCanceled:
			select {
			case <-ctx.Done():
			case <-time.After(c.poll):
			}
		default:
			return cl.explain(err)
		}
	}
	code := int32(0)
	switch {
	case status.ExitCode != nil:
		code = *status.ExitCode
	case status.Report != nil:
		code = status.Report.ExitCode
	}
	if c.json {
		row := jsonCommand{ID: status.Id, Title: status.Title, State: "exited", ExitCode: &code, Signal: status.Signal}
		if status.Report != nil {
			row.OutputPath = status.Report.OutputPath
		}
		if err := c.printJSON(row); err != nil {
			return err
		}
	} else if view := status.GetReport().GetAgentView(); view != "" {
		c.out("%s", view)
		if !strings.HasSuffix(view, "\n") {
			c.out("\n")
		}
	} else {
		outcome := fmt.Sprintf("exit %d", code)
		if status.Signal != "" {
			outcome = "ended by " + status.Signal
		}
		if status.CaptureError != "" {
			outcome += " (" + status.CaptureError + ")"
		}
		c.out("[lazybox] %s → %s\n", status.Title, outcome)
		if path := status.GetReport().GetOutputPath(); path != "" {
			c.out("[lazybox] full output: %s\n", path)
		}
	}
	if code != 0 {
		return processExit(code)
	}
	return nil
}
