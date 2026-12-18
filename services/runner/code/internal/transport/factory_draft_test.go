package transport

import (
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"testing"
)

func TestFactoryDraftSurvivesClientLossAndConfirmsOnce(t *testing.T) {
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
	if _, err = f.client.SaveFactoryDraft(ctx, &pb.SaveFactoryDraftRequest{Slot: "direct", ExpectedRevision: d.Revision}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.client.ConfirmFactoryDraft(ctx, start); err == nil {
		t.Fatal("confirmed discarded draft")
	}
}
