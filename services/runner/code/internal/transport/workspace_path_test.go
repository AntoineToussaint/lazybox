package transport

import (
	"os"
	"path/filepath"
	"testing"
)

// An activity reader is told a file's name under the conversation's working
// directory and no name elsewhere, whichever spelling of that directory the
// agent's process used.
func TestWorkspacePathServesOnlyNamesUnderTheWorkingDirectory(t *testing.T) {
	real := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(real); err == nil {
		real = resolved
	}
	link := filepath.Join(t.TempDir(), "workspace")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	for _, tc := range []struct {
		name, cwd, path, want string
	}{
		{"a file below", real, filepath.Join(real, "api", "owner.go"), "api/owner.go"},
		{"a relative name is under the directory", real, filepath.Join("api", "owner.go"), "api/owner.go"},
		{"a name that only starts with dots", real, filepath.Join(real, "..cache", "a"), "..cache/a"},
		{"the directory reached by a link, the file named as the filesystem resolves it", link, filepath.Join(real, "a.go"), "a.go"},
		{"the directory reached by a link, the file named through the link", link, filepath.Join(link, "a.go"), "a.go"},
		{"the directory itself", real, real, ""},
		{"its parent", real, filepath.Join(real, "..", "elsewhere.go"), ""},
		{"a sibling whose name starts alike", real, real + "-other/a.go", ""},
		{"a relative name that climbs out", real, filepath.Join("..", "elsewhere.go"), ""},
		{"elsewhere on the machine", real, "/etc/passwd", ""},
		{"a conversation with no directory", "", "/etc/passwd", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := workspacePath(workspaceRoots(tc.cwd), tc.path)
			if got != tc.want || ok != (tc.want != "") {
				t.Fatalf("%q under %q: %q, %v; want %q", tc.path, tc.cwd, got, ok, tc.want)
			}
		})
	}
}
