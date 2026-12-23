package main

import (
	"fmt"
	"strings"

	"connectrpc.com/connect"
	workitems "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func (c *cli) itemsReady(args []string) error {
	f := c.flags("items ready")
	workspace := f.String("workspace", "", "workspace containing the tracked pull request")
	head := f.String("head", "", "full pull request head SHA")
	pos, err := c.parse(f, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || pos[0] == "" || len(*head) != 40 || !isCommit(*head) {
		return fail(exitUsage, "usage: lazybox items ready <pull request> --head FULL_SHA")
	}
	cl, err := c.dial()
	if err != nil {
		return err
	}
	req := &pb.ListLinksRequest{Focused: true}
	if req.SessionId, req.CollectionId, err = c.itemScope(cl, *workspace); err != nil {
		return err
	}
	links, err := got(cl.ListLinks(c.ctx, connect.NewRequest(req)))
	if err != nil {
		return err
	}
	link, err := pickPullRequest(links.Links, pos[0])
	if err != nil {
		return err
	}
	pr, err := got(cl.GetPullRequest(c.ctx, connect.NewRequest(&pb.GetPullRequestRequest{CollectionId: link.CollectionId, Member: link.Member, ReadinessFor: link.Item.Ref})))
	if err != nil {
		return err
	}
	return c.printReadiness(link.Item.Ref.Key, *head, pr)
}

func (c *cli) printReadiness(key, head string, pr *pb.PullRequestStatus) error {
	repo, n, ok := workitems.ParseGitHubKey(key)
	if !ok || !pr.GetFound() || !strings.EqualFold(repo, pr.GithubRepository) || pr.Number != n || len(pr.Readiness) == 0 {
		return fail(exitFailure, "missing readiness evidence for %s, check Runner version", key)
	}
	if !strings.EqualFold(head, pr.HeadSha) {
		return fail(exitFailure, "%s head changed, expected %s, got %s", key, head, pr.HeadSha)
	}
	if c.json {
		if err := c.printProtoJSON(pr); err != nil {
			return err
		}
	} else {
		fmt.Fprintln(c.stdout, key, pr.HeadSha)
	}
	ready := true
	for _, row := range pr.Readiness {
		label := "PASS"
		if !row.GetPassed() {
			label = "BLOCKED"
			ready = false
		}
		if !c.json {
			fmt.Fprintln(c.stdout, label, printable(row.GetName()), printable(row.GetDetail()), printable(row.GetUrl()))
		}
	}
	if !ready {
		return fail(exitFailure, "%s is not ready", key)
	}
	return nil
}
