// Package extensiontest supplies pre-existing extension installations for compatibility tests.
package extensiontest

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

//go:embed testdata/disk-cleanup testdata/edit-messages testdata/model-catalog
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
