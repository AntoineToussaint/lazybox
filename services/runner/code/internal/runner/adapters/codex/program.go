package codex

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

// Codex locates native helpers next to its executable. Launch the package's
// entry point when PATH exposes it through a symlink without its companions.
func codexProgram(binary string) string {
	if binary == "" {
		binary = "codex"
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		return binary
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved == path {
		return path
	}
	helper := "codex-code-mode-host"
	if filepath.Ext(resolved) == ".exe" {
		helper += ".exe"
	}
	if !packagedHelper(path, helper) && packagedHelper(resolved, helper) {
		return resolved
	}
	return path
}

func packagedHelper(program, name string) bool {
	info, err := os.Stat(filepath.Join(filepath.Dir(program), name))
	return err == nil && info.Mode().IsRegular() && (info.Mode().Perm()&0111 != 0 || filepath.Ext(name) == ".exe")
}

// Codex starts helpers on demand, potentially long after a package manager
// has removed the original version. Keep a single resolved package together
// for the host lifetime. Leave standalone executables alone.
func hostedProgram(binary, root string) (string, error) {
	src, err := exec.LookPath(binary)
	if err != nil {
		return binary, nil
	}
	src, err = filepath.EvalSymlinks(src)
	if err != nil {
		return binary, nil
	}
	ext := filepath.Ext(src)
	if filepath.Base(src) != "codex" && filepath.Base(src) != "codex.exe" {
		return binary, nil
	}
	if !packagedHelper(src, "codex-code-mode-host"+ext) {
		return binary, nil
	}
	names := []string{filepath.Base(src), "codex-code-mode-host" + ext}
	if helper := "codex-exec-server" + ext; packagedHelper(src, helper) {
		names = append(names, helper)
	}
	dir, err := os.MkdirTemp(root, "codex-")
	if err != nil {
		return "", err
	}
	for _, name := range names {
		path, err := filepath.EvalSymlinks(filepath.Join(filepath.Dir(src), name))
		if err != nil {
			return "", err
		}
		if err := preserveExecutable(path, filepath.Join(dir, name)); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, names[0]), nil
}

func preserveExecutable(src, dst string) error {
	if err := cloneExecutable(src, dst); err == nil {
		return nil
	}
	// Separate volumes and filesystems without cloning support.
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}
