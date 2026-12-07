package main

import (
	"fmt"
	"strings"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// The mission verb drives planned missions (planned_mission.go) and the
// owner's maintenance. Legacy missions are retired: ls and show still read
// them, every other legacy verb says so.

const missionUsage = `Usage:
  lazybox mission pilot|review help
  lazybox mission [ls] | show ID              (read retired legacy missions)
  lazybox mission preflight|quiesce|drain-legacy|retire-legacy`

const legacyMissionRetired = "legacy missions are retired; use planned missions: lazybox mission pilot help (MISSIONS.md)"

func (c *cli) mission(args []string) error {
	if len(args) == 0 {
		return c.missionTasks(args)
	}
	if c.getenv("LAZYBOX_V2_MISSION") != "" && args[0] != "review" && args[0] != "pilot" || args[0] == "status" || args[0] == "task" || args[0] == "check" || args[0] == "post" || args[0] == "report" || args[0] == "signoff" || args[0] == "findings" || args[0] == "respond" || args[0] == "plan" && len(args) > 1 && args[1] == "put" {
		return c.plannedParticipant(args)
	}
	if args[0] == "pilot" || args[0] == "review" {
		return c.plannedMission(args[0], args[1:])
	}
	if c.subcommandHelp(args, missionUsage) {
		return nil
	}
	switch args[0] {
	case "quiesce", "preflight", "drain-legacy", "retire-legacy":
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
	case "ls", "show":
		return c.missionTasks(args)
	case "board", "why", "cancel", "start", "new", "accept", "reject", "integrate", "promote", "plan", "approve", "budget":
		return fail(exitDenied, "%s", legacyMissionRetired)
	}
	if strings.HasPrefix(args[0], "-") {
		return c.missionTasks(args)
	}
	fmt.Fprintln(c.stderr, missionUsage)
	return fail(exitUsage, "unknown mission command %q", args[0])
}
