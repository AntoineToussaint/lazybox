// Package extensiontest supplies pre-existing extension installations for compatibility tests.
package extensiontest

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// mission-planning is version 1.0.0 as Lazybox shipped it (#186), an older
// version of an example it still ships: a Runner start updates it.
//
//go:embed testdata/disk-cleanup testdata/edit-messages testdata/model-catalog testdata/mission-planning
var folders embed.FS

func Install(t *testing.T, dir, id string) {
	t.Helper()
	source, err := fs.Sub(folders, "testdata/"+id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(filepath.Join(dir, id), source); err != nil {
		t.Fatal(err)
	}
}
