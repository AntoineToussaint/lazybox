package main

import (
	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// Repair uses the same owner-only preview and repair RPCs as the banner. It
// never obtains a different credential or rewrites Git/Runner records itself.
func (c *cli) repairWorkspace(args []string) error {
	f := c.flags("workspace repair")
	stop := f.Bool("stop-sessions", false, "end workspace sessions and their commands before repair; conversations are kept")
	positional, err := c.parse(f, args)
	if err != nil {
		return err
	}
	if len(positional) < 2 {
		return fail(exitUsage, "usage: lazybox workspace repair WORKSPACE REPOSITORY... [--stop-sessions]")
	}
	cl, err := c.dial()
	if err != nil {
		return err
	}
	catalog, err := loadCatalog(c.ctx, cl)
	if err != nil {
		return err
	}
	workspace, err := catalog.findWorkspace(positional[0])
	if err != nil {
		return err
	}
	preview, err := got(cl.PreviewWorkspaceDeletion(c.ctx, connect.NewRequest(&pb.CollectionRequest{CollectionId: workspace.Id})))
	if err != nil {
		return err
	}
	if workspace.OwnershipUncertain {
		return fail(exitFailure, "workspace process ownership is unconfirmed; reconcile it before repair")
	}
	// Validate all requested repairs before stopping anything or repairing one.
	names := map[string]bool{}
	for _, name := range positional[1:] {
		found := false
		for _, plan := range preview.Repairs {
			if plan.Repository == name {
				if plan.FromBase || plan.Reclone {
					return fail(exitUsage, "%s needs a recovery choice; use its Repair action in the app", name)
				}
				found = true
			}
		}
		if !found {
			return fail(exitUsage, "%s has no supported repair in this workspace", name)
		}
		if names[name] {
			return fail(exitUsage, "repository %s was named twice", name)
		}
		names[name] = true
	}
	if len(preview.ActiveSessionIds) > 0 && !*stop {
		return fail(exitUsage, "end workspace sessions first, or pass --stop-sessions (conversations are kept)")
	}
	for _, id := range preview.ActiveSessionIds {
		if _, err := got(cl.StopSessionResources(c.ctx, connect.NewRequest(&pb.SessionRequest{SessionId: id}))); err != nil {
			return err
		}
	}
	for _, name := range positional[1:] {
		result, err := got(cl.RepairWorkspaceMember(c.ctx, connect.NewRequest(&pb.RepairWorkspaceMemberRequest{CollectionId: workspace.Id, Repository: name})))
		if err != nil {
			return err
		}
		if c.json {
			if err := c.printProtoJSON(result); err != nil {
				return err
			}
		} else {
			c.out("Repaired %s in %s.\n", name, workspace.Name)
		}
	}
	return nil
}
