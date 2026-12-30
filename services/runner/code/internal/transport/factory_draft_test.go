package transport

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestFactoryDraftSurvivesClientLossAndConfirmsOnce(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	req := &pb.CreatePlannedMissionRequest{Title: "Audit", Goal: "Review a service", ProfileId: "claude-default", Permission: "ask", Deliverable: "report", SpendCapMicrousd: 5000000}
	save := &pb.SaveFactoryDraftRequest{Slot: "direct", Request: req}
	d, err := f.client.SaveFactoryDraft(ctx, save)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.client.SaveFactoryDraft(ctx, save); err == nil {
		t.Fatal("overwrote competing edit")
	}
	if len(f.bench.Planned.List()) != 0 {
		t.Fatal("draft started work")
	}
	reopened := &Service{Bench: f.bench}
	got, err := reopened.GetFactoryDraft(ctx, &pb.GetFactoryDraftRequest{Slot: "direct"})
	if err != nil || got.Revision != d.Revision || got.Request.Goal != req.Goal || got.Confirmed {
		t.Fatal(got, err)
	}
	start := &pb.ConfirmFactoryDraftRequest{Slot: "direct", Revision: d.Revision}
	first, err := f.client.ConfirmFactoryDraft(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	for range 200 {
		again, err := reopened.ConfirmFactoryDraft(ctx, start)
		if err != nil || again.Id != first.Id || again.CoordinatorSession != first.CoordinatorSession || len(f.bench.Planned.List()) != 1 {
			t.Fatal(again, err)
		}
	}
	// A second window read this revision before confirmation and now tries to start.
	got.Request.RequestKey = "other-window"
	stale := &pb.SaveFactoryDraftRequest{Slot: "direct", ExpectedRevision: got.Revision, Request: got.Request}
	if _, err = f.client.SaveFactoryDraft(ctx, stale); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("stale save after confirmation: %v", err)
	}
	if _, err = f.client.SaveFactoryDraft(ctx, &pb.SaveFactoryDraftRequest{Slot: "direct", ExpectedRevision: d.Revision}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("cleared confirmed draft: %v", err)
	}
	again, err := f.client.ConfirmFactoryDraft(ctx, start)
	if err != nil || again.Id != first.Id || len(f.bench.Planned.List()) != 1 {
		t.Fatal(again, err)
	}
	stale.NewProject = true
	next, err := f.client.SaveFactoryDraft(ctx, stale)
	if err != nil || next.Revision == d.Revision || next.Confirmed {
		t.Fatal(next, err)
	}
	replay, err := f.client.SaveFactoryDraft(ctx, stale)
	if err != nil || replay.Revision != next.Revision {
		t.Fatal(replay, err)
	}
	if _, err = f.client.ConfirmFactoryDraft(ctx, start); err == nil {
		t.Fatal("confirmed discarded draft")
	}
}

func TestFactoryDraftLostSaveReply(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	r := &pb.SaveFactoryDraftRequest{Slot: "direct", Request: &pb.CreatePlannedMissionRequest{Goal: "Audit", RequestKey: "save-operation"}}
	first, err := f.client.SaveFactoryDraft(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.client.SaveFactoryDraft(ctx, r)
	if err != nil || again.Revision != first.Revision {
		t.Fatalf("lost save reply cannot be retried: %v %v", again, err)
	}
	r.Request.Goal = "New goal"
	if _, err = f.client.SaveFactoryDraft(ctx, r); err == nil {
		t.Fatal("changed payload accepted")
	}
}

func TestFactoryDraftUnreadableJournal(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	d, err := f.client.SaveFactoryDraft(ctx, &pb.SaveFactoryDraftRequest{Slot: "direct", Request: &pb.CreatePlannedMissionRequest{Goal: "Audit"}})
	if err != nil {
		t.Fatal(err)
	}
	dir := f.bench.Config.State
	if err = os.WriteFile(filepath.Join(dir, "missions-v2", missionv2.CreationID(d.Revision)+".jsonl"), []byte("broken record\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := missionv2.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if len(store.Unreadable()) != 1 {
		t.Fatal(store.Unreadable())
	}
	b := &runner.Bench{Planned: store, Config: f.bench.Config}
	svc := &Service{Bench: b}
	if _, err = svc.GetFactoryDraft(ctx, &pb.GetFactoryDraftRequest{Slot: "direct"}); err == nil {
		t.Fatal("damaged mission offered as unconfirmed draft")
	}
}

func TestFactoryDraftSlotIsolation(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	svc := f.service
	release, err := svc.lockFactoryDraft(t.Context(), "direct")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := svc.GetFactoryDraft(ctx, &pb.GetFactoryDraftRequest{Slot: "roadmap"}); err != nil {
		t.Fatal(err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := svc.SaveFactoryDraft(cancelled, &pb.SaveFactoryDraftRequest{Slot: "direct"}); err == nil {
		t.Fatal("cancelled edit allowed")
	}
}

func TestFactoryDraftConcurrentConfirmations(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	d, err := f.client.SaveFactoryDraft(ctx, &pb.SaveFactoryDraftRequest{Slot: "direct", Request: &pb.CreatePlannedMissionRequest{Title: "Research", Goal: "Research", ProfileId: "claude-default", Permission: "ask", Deliverable: "report", SpendCapMicrousd: 5000000}})
	if err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		m   *pb.PlannedMission
		err error
	}
	const windows = 8
	results := make(chan outcome, windows)
	for range windows {
		go func() {
			m, err := f.client.ConfirmFactoryDraft(ctx, &pb.ConfirmFactoryDraftRequest{Slot: "direct", Revision: d.Revision})
			results <- outcome{m, err}
		}()
	}
	var head string
	for range windows {
		got := <-results
		if got.err != nil || got.m.GetId() != missionv2.CreationID(d.Revision) || got.m.GetCoordinatorSession() == "" || head != "" && head != got.m.GetCoordinatorSession() {
			t.Errorf("confirmation %v %v", got.m, got.err)
		}
		head = got.m.GetCoordinatorSession()
	}
	if len(f.bench.Planned.List()) != 1 {
		t.Fatal("duplicate mission")
	}
}
