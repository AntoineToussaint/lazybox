package repositories

import (
	"context"
	"os"
	"testing"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/collections"
)

// A deleted imported copy cloned again is the importer's again: cloned with
// the account's token, with the fetch refspec and the ownership record, so it
// is refreshed as before.
func TestReviverClonesADeletedImportAsTheImporterDid(t *testing.T) {
	ctx := context.Background()
	source := t.TempDir()
	gitTest(t, source, "init", "-b", "main")
	gitTest(t, source, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "commit", "--allow-empty", "-m", "initial")
	library, err := collections.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer library.Close()
	cloner := &localClone{source: source}
	importer, err := New(t.TempDir(), library, cloner)
	if err != nil {
		t.Fatal(err)
	}
	record, err := importer.Import(ctx, repoFixture(), "fake-token")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(record.Path); err != nil {
		t.Fatal(err)
	}
	asked := 0
	withCredential := func(_ context.Context, use func(string) error) error { asked++; return use("fake-token") }
	if err := importer.Reviver(withCredential)(ctx, record, record.Path); err != nil {
		t.Fatal(err)
	}
	if asked != 1 || cloner.calls != 2 {
		t.Fatalf("credential asked %d times, clones %d", asked, cloner.calls)
	}
	if !importer.owns(record) {
		t.Fatal("the revived copy has no ownership record: the importer would never refresh it again")
	}
	if spec := gitTest(t, record.Path, "config", "--get", "remote.origin.fetch"); spec != "+refs/heads/*:refs/remotes/origin/*" {
		t.Fatalf("fetch refspec %q", spec)
	}
}
