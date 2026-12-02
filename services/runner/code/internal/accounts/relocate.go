package accounts

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Relocate rewrites the provider homes and token files of the subscriptions
// saved under state after state moved (ENVIRONMENTS.md, "Move the
// environments"). Each saved subscription names its provider home by
// absolute path; the Runner hands that path to every agent it starts and
// accepts a prepared profile only at <state>/accounts/<id>/<provider>
// (StoreProfile). move maps a path from before the move to where it is now.
// It answers how many subscriptions it rewrote, and may be run again.
//
// It moves no credential. A provider that ties its sign-in to the home's
// path (Claude Code's native login does, on macOS) asks to sign in again.
func Relocate(state string, move func(string) string) (int, error) {
	if !filepath.IsAbs(state) {
		return 0, errors.New("absolute state required")
	}
	dir := filepath.Join(state, "accounts")
	if _, err := os.Stat(filepath.Join(dir, "profiles.json")); errors.Is(err, os.ErrNotExist) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, "enrollment.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return 0, err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return 0, errors.New("another account enrollment is running")
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	profiles, err := LoadProfiles(state)
	if err != nil {
		return 0, err
	}
	changed := 0
	for i := range profiles {
		home, token := move(profiles[i].Home), move(profiles[i].TokenFile)
		if home != profiles[i].Home || token != profiles[i].TokenFile {
			profiles[i].Home, profiles[i].TokenFile = home, token
			changed++
		}
	}
	if changed == 0 {
		return 0, nil
	}
	return changed, writeProfiles(dir, profiles)
}
