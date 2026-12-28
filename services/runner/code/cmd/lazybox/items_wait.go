package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	workitems "github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/items"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// `lazybox items wait`: block until a tracked pull request's checks settle on
// one commit, and say how they ended (GITHUB.md "Waiting for checks").
//
// An agent used to write this by hand around `gh`: poll until GitHub knows
// the new head, sleep "long enough" for checks to register, watch them, then
// list them again to see which failed. `gh pr checks --watch` alone can
// settle on the previous head's checks. Lazybox already reads every tracked
// pull request (and reads open ones every minute while someone waits), so the
// wait reads the Runner's snapshot, never GitHub: it is tied to a commit, it
// does not spend the person's rate limit, and its exit status is the outcome.

const itemsWaitUsage = `Usage:
  lazybox items wait [<pull request>] [--head SHA] [--timeout 45m] [--merge METHOD [--archive]]
    <pull request>: 310, #310, owner/name#310 or its URL; the default is the
    workspace's only open pull request. --head defaults to this checkout's
    HEAD when it is on the pull request's branch, else the head Lazybox last read.
    --merge squash|merge|rebase requires a named pull request and full --head.
    --archive archives the workspace after merge only if no sessions are active.
    A superseded head or a merge without a matching head ends the wait with exit 1.`

// waitOutcome is what a wait ended on, for --json and the message.
type waitOutcome struct {
	CurrentHead string   `json:"currentHead,omitempty"`
	PullRequest string   `json:"pullRequest"`
	URL         string   `json:"url,omitempty"`
	Head        string   `json:"head"`
	State       string   `json:"state"`
	Checks      string   `json:"checks"`
	Total       uint32   `json:"total"`
	Failing     []string `json:"failing,omitempty"`
	Archived    bool     `json:"archived,omitempty"`
	Reached     bool     `json:"reached"`
}

func (c *cli) itemsWait(args []string) error {
	f := c.flags("items wait")
	method := f.String("merge", "", "merge this commit after successful checks (squash, merge or rebase)")
	archive := f.Bool("archive", false, "archive the inactive workspace after confirmed merge")
	workspace := f.String("workspace", "", "the workspace (default: the one this agent works in)")
	head := f.String("head", "", "the commit whose checks to wait for (default: this checkout's HEAD on the pull request's branch)")
	timeout := f.Duration("timeout", 45*time.Minute, "give up after this long (exit 5)")
	positional, err := c.parse(f, args)
	if err != nil {
		return err
	}
	if len(positional) > 1 {
		fmt.Fprintln(c.stderr, itemsWaitUsage)
		return fail(exitUsage, "lazybox items wait takes at most one pull request")
	}
	if *head != "" && !isCommit(*head) {
		return fail(exitUsage, "--head is a commit SHA (7 to 40 hex digits)")
	}
	if *archive && *method == "" {
		return fail(exitUsage, "--archive requires --merge")
	}
	if *method != "" {
		if *method != "merge" && *method != "squash" && *method != "rebase" {
			return fail(exitUsage, "--merge takes squash, merge or rebase")
		}
		if len(positional) != 1 || positional[0] == "" || len(*head) != 40 {
			return fail(exitUsage, "--merge requires a named pull request and --head with the full commit SHA")
		}
	}
	cl, err := c.dial()
	if err != nil {
		return err
	}
	request := &pb.ListLinksRequest{Focused: true}
	if request.SessionId, request.CollectionId, err = c.itemScope(cl, *workspace); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(c.ctx, *timeout)
	defer cancel()
	want := ""
	if len(positional) == 1 {
		want = positional[0]
	}
	target, said := strings.ToLower(*head), ""
	var progress headProgress
	// look reads the pull request once and says whether the wait is over,
	// with its result. The last look, after the deadline, ends it either way.
	look := func(ctx context.Context, last bool) (bool, error) {
		// Focused: open pull requests are read every minute while this waits.
		links, err := got(cl.ListLinks(ctx, connect.NewRequest(request)))
		if err != nil {
			return false, err
		}
		link, err := pickPullRequest(links.Links, want)
		if err != nil {
			return true, err
		}
		// The pull request is chosen once: "the only open one" stops being
		// open when it merges, which is the end this wait reports, and
		// another one opened meanwhile is not the one it waits for.
		want = link.Item.GetRef().GetKey()
		item, name := link.Item, itemName(link.Item)
		pr := item.GetPullRequest()
		// TrackingError covers every branch and item in the workspace. It
		// cannot establish a failure of this PR. Wait for its own observation.
		if pr != nil && target == "" {
			target = c.localHead(pr.Head)
			if target == "" {
				target = pr.HeadSha
				fmt.Fprintf(c.stderr, "[lazybox] waiting for %s at %s, the head Lazybox last read; pass --head SHA to wait for a newer push\n", name, short(target))
			}
		}
		// A merge on a replacement head must not authorize a follow-up for
		// the observed target, even on the first read of that merge.
		if pr != nil && progress.superseded(pr.HeadSha, target) {
			return true, c.waitResult(waitOutcome{PullRequest: name, URL: printable(item.GetUrl()), Head: target, CurrentHead: progress.replacement, State: "superseded"})
		}
		if line := waitingLine(name, target, pr); line != said && line != "" {
			said = line
			fmt.Fprintln(c.stderr, "[lazybox] "+line)
		}
		if outcome, done := settled(item, target); done {
			if *method != "" && outcome.Reached {
				if last || ctx.Err() != nil {
					return true, fail(exitTimeout, "wait expired before auto-merge")
				}
				// finishPull verifies the selected PR live before any write.
				if err := finishPull(ctx, cl, link, *method, *archive, &outcome); err != nil {
					return true, err
				}
			}
			return true, c.waitResult(outcome)
		}
		if last {
			return true, fail(exitTimeout, "%s", timedOut(name, target, pr, *timeout))
		}
		return false, nil
	}
	for {
		done, err := look(ctx, false)
		if done || (err != nil && ctx.Err() == nil) {
			return err
		}
		if err == nil {
			select {
			case <-time.After(c.poll):
				continue
			case <-ctx.Done():
			}
		}
		// The deadline passed, possibly in the middle of a read: one last
		// read says where things stand (which head GitHub shows, whether
		// its checks run), rather than a timeout that says nothing.
		final, cancelFinal := context.WithTimeout(c.ctx, 10*time.Second)
		_, err = look(final, true)
		unanswered := final.Err() != nil
		cancelFinal()
		if err != nil && unanswered && c.ctx.Err() == nil {
			return fail(exitTimeout, "the pull request's checks did not settle within %s, and the Runner did not answer after it", *timeout)
		}
		return err
	}
}

// pickPullRequest is the delivered pull request want names, or the only open one.
func pickPullRequest(links []*pb.ItemLink, want string) (*pb.ItemLink, error) {
	var delivered, open []*pb.ItemLink
	for _, l := range links {
		// Only a PR can be linked as delivers. Its kind arrives with the
		// first provider read, after the link and its canonical key exist.
		if l.GetRole() != workitems.RoleDelivers || l.GetCollectionDeleted() {
			continue
		}
		if l.Item.GetKind() == "" {
			ref := l.Item.GetRef()
			if _, _, ok := workitems.ParseGitHubKey(ref.GetKey()); !ok || ref.GetProvider() != "github" {
				continue
			}
		} else if l.Item.GetKind() != workitems.KindPullRequest {
			continue
		}
		delivered = append(delivered, l)
		if category := l.Item.GetState().GetCategory(); category != "merged" && category != "closed" {
			open = append(open, l)
		}
	}
	if want == "" {
		switch len(open) {
		case 1:
			return open[0], nil
		case 0:
			return nil, fail(exitNotFound, "this workspace has no open pull request tracked; `lazybox items` lists what it delivers, `lazybox link URL` adds one")
		}
		var names []string
		for _, l := range open {
			names = append(names, itemName(l.Item))
		}
		return nil, fail(exitUsage, "this workspace has %d open pull requests (%s): name one", len(open), strings.Join(names, ", "))
	}
	key, number := pullRequestKey(want)
	if key == "" && number == "" {
		return nil, fail(exitUsage, "%q is not a pull request: give 310, #310, owner/name#310 or its URL", want)
	}
	var found []*pb.ItemLink
	for _, l := range delivered {
		k := l.Item.GetRef().GetKey()
		if (key != "" && strings.EqualFold(k, key)) || (key == "" && strings.HasSuffix(k, "#"+number)) {
			found = append(found, l)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return nil, fail(exitNotFound, "%s is not a pull request this workspace delivers; `lazybox link URL` tracks one", printable(want))
	}
	return nil, fail(exitUsage, "#%s names pull requests in several repositories: give owner/name#%s", number, number)
}

// pullRequestKey reads 310, #310, owner/name#310 or a pull request URL: a full
// key (owner/name#N) when the repository is named, else the number alone.
func pullRequestKey(s string) (key, number string) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/pull/") {
		if r, ok := workitems.ResolveGitHub(itemURL(s)); ok && r.Kind == workitems.KindPullRequest {
			return r.Ref.Key, ""
		}
		return "", ""
	}
	repository, n, _ := strings.Cut(s, "#")
	if !strings.Contains(s, "#") {
		repository, n = "", s
	}
	if _, err := strconv.ParseUint(n, 10, 64); err != nil || n == "" {
		return "", ""
	}
	if repository == "" {
		return "", n
	}
	if strings.Count(repository, "/") != 1 {
		return "", ""
	}
	return repository + "#" + n, ""
}

// Before the push is visible, a different head is expected. After seeing
// the target, require a second matching observation to tolerate a stale read.
type headProgress struct {
	seen        bool
	replacement string
}

func (p *headProgress) superseded(head, target string) bool {
	if sameCommit(head, target) {
		p.seen = true
		p.replacement = ""
		return false
	}
	if !p.seen || len(head) != 40 || !isCommit(head) {
		return false
	}
	confirmed := strings.EqualFold(p.replacement, head)
	p.replacement = head
	return confirmed
}

// settled says whether the wait is over: the pull request ended, or its
// checks on target finished. Checks that GitHub has not reported yet ("none")
// are still to come: right after a push, the head has none.
func settled(item *pb.Item, target string) (waitOutcome, bool) {
	pr := item.GetPullRequest()
	out := waitOutcome{PullRequest: itemName(item), URL: printable(item.GetUrl()), Head: target, State: item.GetState().GetCategory()}
	if pr == nil {
		return out, false
	}
	out.Checks, out.Total = pr.Checks, pr.ChecksTotal
	for _, check := range pr.FailingChecks {
		out.Failing = append(out.Failing, printable(check.Name)+" "+printable(check.Url))
	}
	switch out.State {
	case "merged":
		// A wait can begin after the PR merged, before any prior observation.
		if !sameCommit(pr.HeadSha, target) {
			out.State, out.CurrentHead = "superseded", pr.HeadSha
			if pr.HeadSha == "" {
				out.State = "unconfirmed"
			}
			out.Checks, out.Total, out.Failing = "", 0, nil
			return out, true
		}
		out.Reached = true
		return out, true
	case "closed":
		return out, true
	}
	if !sameCommit(pr.HeadSha, target) {
		return out, false
	}
	switch pr.Checks {
	case "success":
		out.Reached = true
		return out, true
	case "failure", "incomplete":
		return out, true
	}
	return out, false
}

func (c *cli) waitResult(o waitOutcome) error {
	message := o.PullRequest + " " + short(o.Head) + ": "
	switch {
	case o.State == "superseded":
		message += "superseded by " + short(o.CurrentHead) + ". This wait has ended."
	case o.State == "unconfirmed":
		message += "pull request merged but its head could not be verified"
	case o.State == "merged":
		message += "merged"
		if o.Archived {
			message += ", workspace archived"
		}
	case o.State == "closed":
		message += "closed without merging"
	case o.Checks == "success":
		message += fmt.Sprintf("checks passed (%d)", o.Total)
	case o.Checks == "failure":
		message += fmt.Sprintf("checks failed (%d of %d)", len(o.Failing), o.Total)
	default:
		message += fmt.Sprintf("more checks (%d) than Lazybox reads at once, none of those read failing: see %s", o.Total, o.URL)
	}
	if c.json {
		if err := c.printJSON(o); err != nil {
			return err
		}
	} else {
		c.out("%s\n", message)
		for _, f := range o.Failing {
			c.out("    ✕ %s\n", f)
		}
	}
	if o.Reached {
		return nil
	}
	return exitError{exitFailure, errors.New(message)}
}

// waitingLine says what the wait waits for now; said when it changes.
func waitingLine(name, target string, pr *pb.ItemPullRequest) string {
	switch {
	case pr == nil:
		return name + ": waiting for the first GitHub update"
	case !sameCommit(pr.HeadSha, target):
		return fmt.Sprintf("%s: waiting for GitHub to show %s (its head is %s)", name, short(target), short(pr.HeadSha))
	case pr.Checks == "pending":
		return fmt.Sprintf("%s %s: checks running (%d)", name, short(target), pr.ChecksTotal)
	case pr.Checks == "none" || pr.Checks == "":
		return fmt.Sprintf("%s %s: no checks reported yet", name, short(target))
	}
	return ""
}

func timedOut(name, target string, pr *pb.ItemPullRequest, after time.Duration) string {
	switch {
	case pr == nil:
		return fmt.Sprintf("%s was not read within %s", name, after)
	case !sameCommit(pr.HeadSha, target):
		return fmt.Sprintf("%s still shows head %s, not %s, after %s: was it pushed?", name, short(pr.HeadSha), short(target), after)
	case pr.Checks == "none" || pr.Checks == "":
		return fmt.Sprintf("%s %s has no checks after %s: does this repository run any on it?", name, short(target), after)
	}
	return fmt.Sprintf("%s %s: checks still running after %s", name, short(target), after)
}

// localHead is this checkout's HEAD when it is on branch: the commit an agent
// just pushed, which GitHub may not show yet.
func (c *cli) localHead(branch string) string { return localHead(c.ctx, "", branch) }

// localHead reads the branch and the commit of dir's HEAD (the current
// folder when dir is empty) apart: `git rev-parse --abbrev-ref HEAD HEAD`
// abbreviates both, and prints the branch twice. A detached HEAD is on no
// branch.
func localHead(ctx context.Context, dir, branch string) string {
	if branch == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	git := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		out, err := cmd.Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	if git("symbolic-ref", "--quiet", "--short", "HEAD") != branch {
		return ""
	}
	if commit := git("rev-parse", "--verify", "HEAD^{commit}"); isCommit(commit) {
		return commit
	}
	return ""
}

func isCommit(s string) bool {
	if len(s) < 7 || len(s) > 40 {
		return false
	}
	for _, r := range strings.ToLower(s) {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// sameCommit compares a full SHA with a full or abbreviated one.
func sameCommit(full, target string) bool {
	return full != "" && target != "" && strings.HasPrefix(strings.ToLower(full), strings.ToLower(target))
}

func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// finishPull uses the owner's existing Runner permissions. Re-read GitHub
// before writing: ListLinks is a snapshot and can outlive a new review or run.
func finishPull(ctx context.Context, cl *client, link *pb.ItemLink, method string, archive bool, out *waitOutcome) error {
	repo, number, ok := workitems.ParseGitHubKey(link.Item.GetRef().GetKey())
	if !ok || link.CollectionId == "" || link.CollectionDeleted || link.Member == "" {
		return fail(exitFailure, "auto-merge needs a tracked GitHub pull request on a workspace repository")
	}
	fresh, err := got(cl.GetPullRequest(ctx, connect.NewRequest(&pb.GetPullRequestRequest{CollectionId: link.CollectionId, Member: link.Member})))
	if err != nil {
		return err
	}
	matches := func(p *pb.PullRequestStatus) bool {
		return p.GetFound() && strings.EqualFold(p.GithubRepository, repo) && p.Number == number && p.HeadSha == out.Head
	}
	if !matches(fresh) {
		return fail(exitFailure, "could not confirm %s at %s on this workspace branch", out.PullRequest, out.Head)
	}
	if fresh.State != "merged" {
		if fresh.State != "open" || fresh.Draft || fresh.ChecksState != "success" || fresh.MergeableState != "clean" ||
			(fresh.ReviewDecision != "" && fresh.ReviewDecision != "approved") {
			return fail(exitFailure, "auto-merge stopped: state %s, draft %t, checks %s, mergeability %s, review %s",
				fresh.State, fresh.Draft, fresh.ChecksState, fresh.MergeableState, fresh.ReviewDecision)
		}
		merged, err := got(cl.MergePullRequest(ctx, connect.NewRequest(&pb.MergePullRequestRequest{
			CollectionId: link.CollectionId, Member: link.Member, Number: number, Method: method, ExpectedHead: out.Head,
		})))
		if err != nil {
			return err
		}
		if !matches(merged) || merged.State != "merged" {
			return fail(exitFailure, "merge requested but not confirmed for %s at %s", out.PullRequest, out.Head)
		}
	}
	out.State = "merged"
	if archive {
		// Never end sessions. The Runner checks ownership under the archive lock.
		_, err := got(cl.ArchiveCollection(ctx, connect.NewRequest(&pb.CollectionRequest{CollectionId: link.CollectionId})))
		if err != nil {
			return fmt.Errorf("%s merged, workspace archive failed: %w", out.PullRequest, err)
		}
		out.Archived = true
	}
	return nil
}

// Only recognize an exact read-only invocation. A shell wrapper may do
// additional work after waiting, and must retain its completion message.
func plainCheckWait(argv []string) (string, string) {
	if len(argv) != 6 || argv[0] != "lazybox" || argv[1] != "items" || argv[2] != "wait" || argv[4] != "--head" || len(argv[5]) != 40 || !isCommit(argv[5]) {
		return "", ""
	}
	key, number := pullRequestKey(argv[3])
	if key != "" {
		return key, strings.ToLower(argv[5])
	}
	if number != "" {
		return "#" + number, strings.ToLower(argv[5])
	}
	return "", ""
}
