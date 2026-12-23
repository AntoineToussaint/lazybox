package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// isolateVerification is the command boundary: verification never inherits a
// reviewer credential, user home, network beyond loopback, or write access to
// the host tree. No supported isolation runtime means no execution, never a
// host fallback.
//
// Loopback is allowed because tests start local servers (a Vite dev server,
// a fixture Runner) and connect to them on 127.0.0.1. On Linux bubblewrap's
// own network namespace has only its own loopback interface, which it brings
// up: the command reaches the servers it started and nothing else, not even
// the host's loopback. Seatbelt on macOS has no private network namespace,
// and its only address filter is "localhost", which means this machine's
// own addresses: the command may listen and connect there, and cannot
// connect to any other machine (loopbackProfile).
//
// hw.pagesize_compat is what the numeric HW_PAGESIZE MIB resolves to on
// arm64: without it no Go program (a test binary `go test` built, for one)
// gets past its runtime's start.
//
// loopbackProfile is the only network a macOS verification command has:
// binding, listening and connecting on this machine's addresses. A
// connection to any other machine is refused (EPERM) before a packet leaves.
// Seatbelt cannot narrow it further: it accepts no literal address (only "*"
// or "localhost"), and it does not check the peer a listening socket accepts,
// so a server the test binds to a wildcard address is reachable from the
// network, unless the macOS firewall stops it, for the command's lifetime
// (MaxDurationMs). The host's own loopback services are reachable too.
const loopbackProfile = `(allow network-bind network-inbound (local ip "localhost:*"))(allow network-outbound (remote ip "localhost:*"))`

// appleGitLookup bounds `xcrun --find git`. It once had five seconds, which a
// loaded machine (CI) exceeded: the lookup failed silently, the sandbox ran
// the /usr/bin/git launcher, which cannot load Xcode's libxcrun inside it,
// and every git command in a verification failed. The answer is kept once
// found, so only a Runner's first verification waits for it.
var appleGitLookup = 2 * time.Minute

// findAppleGit runs `xcrun --find git`; a test replaces it.
var findAppleGit = func(ctx context.Context, home, tmp string) (string, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/xcrun", "--find", "git")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + home, "TMPDIR=" + tmp}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

var appleGitFound struct {
	sync.Mutex
	path string
}

// appleGit is the Git binary Apple's selected developer tools provide, or ""
// when there is none (no developer tools: git cannot run, inside the sandbox
// or out). A lookup that did not answer in time is an error: a verification
// run without it would fail every git command, with a cause nobody could read.
func appleGit(home, tmp string) (string, error) {
	appleGitFound.Lock()
	defer appleGitFound.Unlock()
	if appleGitFound.path != "" {
		if _, err := os.Stat(appleGitFound.path); err == nil {
			return appleGitFound.path, nil
		}
		appleGitFound.path = "" // the developer tools changed: look again
	}
	ctx, cancel := context.WithTimeout(context.Background(), appleGitLookup)
	defer cancel()
	git, err := findAppleGit(ctx, home, tmp)
	if ctx.Err() != nil {
		return "", fmt.Errorf("could not find Apple's git for the verification sandbox: xcrun --find git did not answer within %s", appleGitLookup)
	}
	if err != nil || !filepath.IsAbs(git) || filepath.Base(git) != "git" {
		return "", nil
	}
	appleGitFound.path = git
	return git, nil
}

func isolateVerification(spec Spec) (Spec, error) {
	root, err := filepath.EvalSymlinks(spec.Cwd)
	if err != nil {
		return spec, err
	}
	cwd := root
	if spec.VerificationRoot != "" {
		root, err = filepath.EvalSymlinks(spec.VerificationRoot)
		if err != nil {
			return spec, err
		}
		rel, err := filepath.Rel(root, cwd)
		if err != nil || !filepath.IsLocal(rel) {
			return spec, errors.New("verification member outside the disposable checkout")
		}
		spec.VerificationRoot = root
	}
	// Allocate a fresh directory: a repository cannot pre-create a symlink
	// at HOME or reserve its name to prevent verification.
	home, err := os.MkdirTemp(root, ".verification-home-")
	if err != nil {
		return spec, fmt.Errorf("create private verification home: %w", err)
	}
	tmp := filepath.Join(home, "tmp")
	if err := os.Mkdir(tmp, 0700); err != nil {
		return spec, err
	}
	spec.Cwd = cwd
	searchPath := "/usr/bin:/bin:/usr/sbin:/sbin:/usr/local/bin:/opt/homebrew/bin"
	switch runtime.GOOS {
	case "darwin":
		sandbox, err := exec.LookPath("sandbox-exec")
		if err != nil {
			return spec, errors.New("verification requires sandbox-exec")
		}
		profile := `(version 1)(deny default)(import "dyld-support.sb")(allow syscall* mach-bootstrap process-exec process-fork)(allow sysctl-read (sysctl-name "hw.ncpu" "hw.activecpu" "hw.physicalcpu" "hw.logicalcpu" "hw.memsize" "hw.pagesize" "hw.pagesize_compat" "hw.optional.arm64" "kern.ostype" "kern.osrelease" "kern.osversion" "kern.version" "kern.argmax"))(allow file-read-metadata)`
		for _, path := range []string{"/System/Library", "/usr/bin", "/usr/sbin", "/usr/lib", "/usr/libexec", "/usr/share", "/bin", "/sbin", "/Library/Developer", "/usr/local/bin", "/usr/local/lib", "/opt/homebrew/Cellar", "/opt/homebrew/opt", "/opt/homebrew/bin"} {
			profile += "(allow file-read* file-map-executable (subpath " + strconv.Quote(path) + "))"
		}
		// Homebrew Node loads OpenSSL configuration during startup. Grant
		// only this file, excluding adjacent keys, stores and other settings.
		profile += `(allow file-read-data (regex #"^/(opt/homebrew|usr/local)/etc/openssl(@[0-9]+)?/openssl[.]cnf$"))`
		// /usr/bin/git is an xcrun launcher. Resolve Apple's selected Git
		// before entering Seatbelt, without importing the Runner's credentials
		// or granting access to the entire Xcode application.
		git, err := appleGit(home, tmp)
		if err != nil {
			return spec, err
		}
		if git != "" {
			bin := filepath.Join(home, "bin")
			if err := os.Mkdir(bin, 0700); err != nil {
				return spec, err
			}
			if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
				return spec, err
			}
			searchPath = bin + ":" + searchPath
			prefix := filepath.Dir(filepath.Dir(git))
			profile += "(allow file-read* file-map-executable (literal " + strconv.Quote(git) + "))"
			for _, dir := range []string{"libexec/git-core", "share/git-core"} {
				profile += "(allow file-read* file-map-executable (subpath " + strconv.Quote(filepath.Join(prefix, dir)) + "))"
			}
		}
		profile += "(allow file-read* file-write* file-map-executable (subpath " + strconv.Quote(root) + "))"
		profile += `(allow file-read* (literal "/dev/null") (literal "/dev/urandom") (literal "/dev/random"))(allow file-write* (literal "/dev/null"))`
		profile += loopbackProfile
		spec.Argv = append([]string{sandbox, "-p", profile, "--"}, spec.Argv...)
	case "linux":
		sandbox, err := exec.LookPath("bwrap")
		if err != nil {
			return spec, errors.New("verification requires bubblewrap with unprivileged namespaces")
		}
		args := []string{sandbox, "--unshare-all", "--die-with-parent", "--new-session"}
		for _, path := range []string{"/usr", "/bin", "/sbin", "/lib", "/lib64", "/etc/ld.so.cache"} {
			if _, err := os.Stat(path); err == nil {
				args = append(args, "--ro-bind", path, path)
			}
		}
		args = append(args, "--proc", "/proc", "--dev", "/dev", "--bind", root, root, "--chdir", cwd, "--")
		spec.Argv = append(args, spec.Argv...)
	default:
		return spec, errors.New("verification isolation is unavailable on this platform")
	}
	spec.Env = []string{"PATH=" + searchPath, "HOME=" + home, "TMPDIR=" + tmp, "LANG=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	spec.Isolated = true
	if spec.MaxDurationMs <= 0 {
		spec.MaxDurationMs = (15 * time.Minute).Milliseconds()
	}
	return spec, nil
}
