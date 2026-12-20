package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen/genconnect"
)

type mergeFixture struct {
	genconnect.RunnerServiceClient
	current, result *pb.PullRequestStatus
	merge           *pb.MergePullRequestRequest
	archive         *pb.CollectionRequest
	busy            bool
}

func (f *mergeFixture) GetPullRequest(context.Context, *connect.Request[pb.GetPullRequestRequest]) (*connect.Response[pb.PullRequestStatus], error) {
	return connect.NewResponse(f.current), nil
}
func (f *mergeFixture) MergePullRequest(_ context.Context, req *connect.Request[pb.MergePullRequestRequest]) (*connect.Response[pb.PullRequestStatus], error) {
	f.merge = req.Msg
	return connect.NewResponse(f.result), nil
}
func (f *mergeFixture) ArchiveCollection(_ context.Context, req *connect.Request[pb.CollectionRequest]) (*connect.Response[pb.CollectionResponse], error) {
	f.archive = req.Msg
	if f.busy {
		return nil, errors.New("workspace active")
	}
	return connect.NewResponse(&pb.CollectionResponse{}), nil
}

func TestItemsWaitMerge(t *testing.T) {
	link := &pb.ItemLink{CollectionId: "w", Member: "api", Item: &pb.Item{Ref: &pb.ItemRef{Provider: "github", Key: "acme/api#1"}}}
	status := func(state string) *pb.PullRequestStatus {
		return &pb.PullRequestStatus{Found: true, GithubRepository: "Acme/API", Number: 1, State: state, HeadSha: newHead, ChecksState: "success", MergeableState: "clean"}
	}
	for _, tc := range []struct {
		name               string
		change             func(*mergeFixture)
		merge, archive, ok bool
	}{
		{"green", func(*mergeFixture) {}, true, true, true},
		{"already merged", func(f *mergeFixture) { f.current.State = "merged" }, false, true, true},
		{"other PR", func(f *mergeFixture) { f.current.Number = 2 }, false, false, false},
		{"new push", func(f *mergeFixture) { f.current.HeadSha = oldHead }, false, false, false},
		{"rerun", func(f *mergeFixture) { f.current.ChecksState = "pending" }, false, false, false},
		{"changes", func(f *mergeFixture) { f.current.ReviewDecision = "changes_requested" }, false, false, false},
		{"protection", func(f *mergeFixture) { f.current.MergeableState = "blocked" }, false, false, false},
		{"draft", func(f *mergeFixture) { f.current.Draft = true }, false, false, false},
		{"unconfirmed", func(f *mergeFixture) { f.result.State = "open" }, true, false, false},
		{"wrong head merged", func(f *mergeFixture) { f.result.HeadSha = oldHead }, true, false, false},
		{"active", func(f *mergeFixture) { f.busy = true }, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &mergeFixture{current: status("open"), result: status("merged")}
			tc.change(f)
			out := waitOutcome{Head: newHead}
			err := finishPull(context.Background(), &client{RunnerServiceClient: f}, link, "squash", true, &out)
			if (err == nil) != tc.ok || (f.merge != nil) != tc.merge || (f.archive != nil) != tc.archive || out.Archived != tc.ok {
				t.Fatalf("merge=%v archive=%v result=%+v error=%v", f.merge, f.archive, out, err)
			}
			if m := f.merge; m != nil && (m.ExpectedHead != newHead || m.Method != "squash" || m.Number != 1 || m.CollectionId != "w" || m.Member != "api") {
				t.Fatal(m)
			}
			if a := f.archive; a != nil && (a.CollectionId != "w" || len(a.EndSessionIds) != 0) {
				t.Fatal(a)
			}
			if f.busy && !strings.Contains(err.Error(), "merged, workspace archive failed") {
				t.Fatal(err)
			}
		})
	}
}

func TestItemsWaitMergeArguments(t *testing.T) {
	r, env, _ := tracked(t)
	for _, args := range [][]string{{"--archive"}, {"--merge", "squash", "1121"}, {"--merge", "squash", "--head", newHead}, {"1121", "--merge", "rebase", "--head", newHead[:8]}, {"1121", "--head", newHead, "--merge", "bogus"}} {
		if got := r.cli(env, "", append([]string{"items", "wait"}, args...)...); got.code != exitUsage {
			t.Fatalf("%v: %+v", args, got)
		}
	}
}
