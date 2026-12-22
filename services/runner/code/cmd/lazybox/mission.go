package main

import (
	"fmt"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// The mission verb drives planned missions (planned_mission.go) and the
// owner's maintenance.

const missionUsage = `Factory projects use the same commands under lazybox factory and lazybox mission.
Usage:
  lazybox mission pilot|review help
  lazybox mission preflight|quiesce`

func (c *cli) mission(args []string) error {
	if c.subcommandHelp(args, missionUsage+"\n\n"+pilotUsage) {
		return nil
	}
	switch args[0] {
	case "pilot", "review":
		return c.plannedMission(args[0], args[1:])
	case "tree", "file", "status", "board", "task", "check", "post", "report", "signoff", "findings", "respond", "plan":
		return c.plannedParticipant(args)
	}
	if c.getenv("LAZYBOX_V2_MISSION") != "" {
		return fail(exitUsage, "unknown participant command %q", args[0])
	}
	switch args[0] {
	case "quiesce", "preflight":
		if len(args) != 1 {
			return fail(exitUsage, "maintenance takes no mission ID")
		}
		cl, err := c.dial()
		if err != nil {
			return err
		}
		out, err := got(cl.MissionMaintenance(c.ctx, connect.NewRequest(&pb.MissionMaintenanceRequest{Action: args[0]})))
		if err != nil {
			return err
		}
		return c.printProtoJSON(out)
	}
	fmt.Fprintln(c.stderr, missionUsage)
	return fail(exitUsage, "unknown mission command %q", args[0])
}
