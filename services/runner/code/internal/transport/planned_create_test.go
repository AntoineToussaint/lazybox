package transport

import (
	"os/exec"
	"path/filepath"
	"testing"

	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/protobuf/proto"
)

// A creation that does not say is supervised: the per-minute supervisor nudges
// an idle coordinator and two workers may run. Saying false keeps a manual pilot.
func TestPlannedCreationIsSupervisedUnlessToldNot(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	ws := f.createWorkspace(t, "Planned source").Collection
	req := func(key string) *pb.CreatePlannedMissionRequest {
		return &pb.CreatePlannedMissionRequest{RequestKey: key, Title: "Ship search", Goal: "Deliver search", ProfileId: "claude-default", Permission: "ask", SourceCollectionId: ws.Id, SpendCapMicrousd: 1000000}
	}
	omitted, err := f.client.CreatePlannedMission(ctx, req("omitted"))
	if err != nil {
		t.Fatal(err)
	}
	if !omitted.Supervised || omitted.MaxRunningTasks != 2 {
		t.Fatalf("omitted supervised: got supervised=%v workers=%d, want true and 2", omitted.Supervised, omitted.MaxRunningTasks)
	}
	manual := req("manual")
	manual.Supervised = proto.Bool(false)
	off, err := f.client.CreatePlannedMission(ctx, manual)
	if err != nil {
		t.Fatal(err)
	}
	if off.Supervised || off.MaxRunningTasks != 1 {
		t.Fatalf("supervised=false: got supervised=%v workers=%d, want false and 1", off.Supervised, off.MaxRunningTasks)
	}
}

// A member chosen in the repository catalog, as New workspace chooses one,
// starts the mission even when the Runner has no copy yet: the Runner adds it.
func TestPlannedMemberChosenByCatalogIdentity(t *testing.T) {
	t.Setenv("LAZYBOX_V2_CHANNEL", "dev")
	f := newServedRunner(t)
	ctx := bearer(timeout(t), ownerToken)
	root := t.TempDir()
	path := filepath.Join(root, "web")
	for _, args := range [][]string{{"init", "-b", "main", path}, {"-C", path, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "initial"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git fixture: %v %s", err, out)
		}
	}
	if _, err := f.client.ScanRepositoryRoot(ctx, &pb.ScanRepositoryRootRequest{Path: root}); err != nil {
		t.Fatal(err)
	}
	catalog, err := f.client.GetRepositoryCatalog(ctx, &pb.GetRepositoryCatalogRequest{})
	if err != nil {
		t.Fatal(err)
	}
	identity := ""
	for _, e := range catalog.Entries {
		if e.Name == "web" {
			if e.RepositoryId != "" {
				t.Fatalf("the fixture must not be on the Runner yet: %v", e)
			}
			identity = e.Identity
		}
	}
	if identity == "" {
		t.Fatalf("scanned repository not in the catalog: %v", catalog.Entries)
	}
	req := &pb.CreatePlannedMissionRequest{RequestKey: "by-identity", Title: "Ship web", Goal: "Deliver web", ProfileId: "claude-default", Permission: "ask", SpendCapMicrousd: 1000000, Members: []*pb.PlannedStart{{Key: "web", Identity: identity}}}
	m, err := f.client.CreatePlannedMission(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Baseline) != 1 || m.Baseline[0].Key != "web" || m.Baseline[0].RepositoryId == "" || m.Baseline[0].Commit == "" {
		t.Fatalf("baseline: %v", m.Baseline)
	}
	added := ""
	for _, r := range f.bench.Collections.Repositories() {
		if filepath.Base(r.Path) == "web" {
			added = r.ID
		}
	}
	if added == "" || m.Baseline[0].RepositoryId != added {
		t.Fatalf("member repository %q, want the added copy %q", m.Baseline[0].RepositoryId, added)
	}
	retry, err := f.client.CreatePlannedMission(ctx, req)
	if err != nil || retry.Id != m.Id {
		t.Fatalf("retry: %v %v", retry, err)
	}
}
