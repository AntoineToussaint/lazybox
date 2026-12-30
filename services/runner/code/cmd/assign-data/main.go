// Command assign-data is the launcher's offline commit step. Both launch
// locks are held by the parent. Take the actual Runner locks too, since a
// Runner can outlive its launcher. Session hosts can stay at their paths.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/ownerlock"
)

func main() {
	if len(os.Args) != 4 || !filepath.IsAbs(os.Args[1]) {
		fmt.Fprintln(os.Stderr, "Use make swap-data or make restore-data")
		os.Exit(2)
	}
	pid, err := strconv.Atoi(os.Args[3])
	if err != nil || pid <= 0 {
		fmt.Fprintln(os.Stderr, "missing launcher PID")
		os.Exit(2)
	}
	if err := commit(os.Args[1], os.Args[2], pid); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func commit(root, action string, pid int) error {
	if action != "swap-data" && action != "restore-data" {
		return errors.New("unknown assignment")
	}
	for _, channel := range []string{"dev", "working"} {
		lock, err := ownerlock.AcquireExisting(filepath.Join(root, channel, "state", "runner.lock"))
		if err != nil {
			return fmt.Errorf("cannot lock %s Runner: %w", channel, err)
		}
		defer lock.Release()
	}
	// go run may still be compiling when the launcher is interrupted.
	for _, dir := range []string{"managed-build.lock", "dev/launch.lock", "working/launch.lock"} {
		var owner struct{ PID int }
		data, err := os.ReadFile(filepath.Join(root, dir, "owner.json"))
		if err != nil || json.Unmarshal(data, &owner) != nil || owner.PID != pid || syscall.Kill(pid, 0) != nil {
			return fmt.Errorf("lost assignment lock %s", dir)
		}
	}
	path := filepath.Join(root, "data-assignment")
	const swapped = "swapped-v1\n"
	data, err := os.ReadFile(path)
	if err == nil {
		if string(data) != swapped {
			return errors.New("invalid data assignment")
		}
		if action == "restore-data" {
			return os.Remove(path)
		}
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if action == "restore-data" {
		return nil
	}
	f, err := os.CreateTemp(root, ".assignment-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(swapped)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
