package transport

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/agent"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

func TestDeveloperModeFactory(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "working")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	settings, err := f.client.GetRunnerSettings(ctx, &pb.InfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	original := settings.Permission
	request := &pb.CreatePlannedMissionRequest{RequestKey: "developer", Title: "Report", Goal: "Read", ProfileId: "claude-default", Permission: "ask", Deliverable: "report", SpendCapMicrousd: 1000000}
	if _, err = f.client.CreatePlannedMission(ctx, request); err == nil || !strings.Contains(err.Error(), "Developer Mode") {
		t.Fatalf("disabled Factory: %v", err)
	}
	settings.Developer.Mode = "on"
	settings, err = f.client.SaveRunnerSettings(ctx, settings)
	if err != nil {
		t.Fatal(err)
	}
	if choices := f.bench.Preferences.Snapshot().Developer.Choices; len(choices) != 0 {
		t.Fatalf("saving defaults pinned experiments: %v", choices)
	}
	settings.Developer = nil
	settings, err = f.client.SaveRunnerSettings(ctx, settings)
	if err != nil || settings.Developer.Mode != "on" || settings.Permission != original {
		t.Fatal(settings, err)
	}
	if _, err = f.client.CreatePlannedMission(ctx, request); err != nil {
		t.Fatal(err)
	}
}

func TestDeveloperWorkspaceFeedback(t *testing.T) {
	s, a := collectionService(t)
	ctx := t.Context()
	ws := createTestCollection(t, s)
	dest, err := s.CreateCollection(ctx, &pb.CreateCollectionRequest{RequestKey: "feedback", Spec: &pb.CollectionSpec{Name: "Lazybox Dev"}})
	if err != nil {
		t.Fatal(err)
	}
	d := s.Bench.Preferences.Snapshot()
	d.Developer.Mode = "on"
	d.Developer.Workspace = dest.Collection.Id
	d.Developer.Choices = map[string]bool{"workspace-feedback": true}
	if err = s.Bench.Preferences.Save(d); err != nil {
		t.Fatal(err)
	}
	opened, err := s.OpenSession(ctx, &pb.OpenSessionRequest{ProfileId: "claude-default", CollectionId: ws.Id})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := s.Bench.Get(opened.Session.Id)
	cursor := e.Retained()
	a.Session.Events <- agent.Event{Type: "failure", Text: "secret project detail"}
	for {
		record, err := e.Engine.Events(timeout(t), cursor)
		if err != nil {
			t.Fatal(err)
		}
		cursor = record.Sequence
		if strings.Contains(string(record.Value), "secret project detail") {
			break
		}
	}
	if err = e.Engine.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = s.ArchiveCollection(ctx, &pb.CollectionRequest{CollectionId: ws.Id}); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.After(5 * time.Second)
	for {
		doc, err := s.Bench.Artifacts.Get(dest.Collection.Id, "lazybox-workspace-feedback", 0)
		if err == nil {
			if doc.Latest() != 1 || !strings.Contains(doc.Content, "Failure events | 1") || strings.Contains(doc.Content, "secret") {
				t.Fatal(doc.Content)
			}
			receipt := doc.Versions[0].Source.TurnID
			if receipt == "" || receipt == ws.Id || receipt == fmt.Sprintf("%x", sha256.Sum256([]byte(ws.Id))) {
				t.Fatal("feedback source identifies the archived workspace")
			}
			return
		}
		select {
		case <-deadline:
			t.Fatal(err)
		case <-time.After(10 * time.Millisecond):
		}
	}
}
