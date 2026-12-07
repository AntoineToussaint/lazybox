package transport

import (
	"context"
	"os"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
)

// The workspace list carries what the last health check found broken, in
// plain words, and nothing for a workspace whose repositories work: the
// client draws its warnings from it without running Git.
func TestCollectionsCarryTheirBrokenRepositories(t *testing.T) {
	s, _ := collectionService(t)
	ctx := context.Background()
	created := createTestCollection(t, s)
	if _, err := s.Bench.Collections.CheckHealth(ctx, created.Id); err != nil {
		t.Fatal(err)
	}
	listed := func() *pb.Collection {
		t.Helper()
		r, err := s.ListCollections(ctx, &pb.ListCollectionsRequest{})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range r.Collections {
			if c.Id == created.Id {
				return c
			}
		}
		t.Fatal("the workspace is not listed")
		return nil
	}
	if health := listed().Health; len(health) != 0 {
		t.Fatalf("a healthy workspace carries warnings: %+v", health)
	}
	c, err := s.Bench.Collections.Get(created.Id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(c.Members[0].CommonDir); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Bench.Collections.CheckHealth(ctx, created.Id); err != nil {
		t.Fatal(err)
	}
	health := listed().Health
	if len(health) != 2 {
		t.Fatalf("want both repositories of the deleted clone, got %+v", health)
	}
	for _, h := range health {
		if h.State != collections.SourceMissing || h.Detail == "" || (h.Member != "api" && h.Member != "api-next") {
			t.Fatalf("not said in plain words: %+v", h)
		}
	}
	got, err := s.GetCollection(ctx, &pb.CollectionRequest{CollectionId: created.Id})
	if err != nil || len(got.Collection.Health) != 2 {
		t.Fatalf("GetCollection does not carry it: %+v, %v", got, err)
	}
}
