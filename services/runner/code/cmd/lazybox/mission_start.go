package main

import (
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/process"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/commands"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func (c *cli) missionStart(args []string) error {
	f := c.flags("mission start")
	from := f.String("from", "", "tracker link or owner/repository#number")
	preset := f.String("process", process.IssueToPR, "process preset")
	autonomy := f.Int("autonomy", 0, "autonomy 3 or 4 (default from process)")
	workspace := f.String("workspace", "new", "new or same")
	key := f.String("key", "", "idempotency key for retries")
	var roles multiFlag
	f.Var(&roles, "role", "ROLE=provider[:model], repeatable")
	rest, err := c.parse(f, args)
	if err != nil {
		return err
	}
	if len(rest) != 0 || *from == "" || (*autonomy != 0 && *autonomy != 3 && *autonomy != 4) {
		return fail(exitUsage, "use mission start --from <issue> [--autonomy 3|4]")
	}
	req := &pb.CreateMissionRequest{StartFrom: *from, Preset: *preset, RequestedAutonomy: uint32(*autonomy), RequestKey: *key, RoleBindings: map[string]string{}}
	if req.RequestKey == "" {
		req.RequestKey = commands.ID()
	}
	switch *workspace {
	case "new":
	case "same":
		req.CollectionId = c.getenv("LAZYBOX_V2_COLLECTION_ID")
		if req.CollectionId == "" {
			return fail(exitUsage, "--workspace same requires a current workspace")
		}
	default:
		return fail(exitUsage, "--workspace is new or same")
	}
	for _, binding := range roles {
		role, provider, ok := strings.Cut(binding, "=")
		if !ok || role == "" || provider == "" || strings.HasSuffix(provider, ":") || strings.ContainsAny(provider, " =") || req.RoleBindings[role] != "" {
			return fail(exitUsage, "invalid or duplicate --role %q, expected ROLE=provider[:model]", binding)
		}
		req.RoleBindings[role] = provider
	}
	cl, err := c.dial()
	if err != nil {
		return err
	}
	m, err := got(cl.CreateMission(c.ctx, connect.NewRequest(req)))
	if err != nil {
		return err
	}
	if c.json {
		return c.printProtoJSON(m)
	}
	fmt.Fprintln(c.stdout, m.Id)
	return nil
}
