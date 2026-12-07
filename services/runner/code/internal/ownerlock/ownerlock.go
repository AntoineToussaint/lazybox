// Package ownerlock is exclusive ownership of a piece of Runner state,
// held as an advisory lock on a file beside it.
//
// The lock belongs to the open file description, not to the descriptor. A
// child process forked while the lock is held gets a duplicate of every
// descriptor and keeps it until it executes, or for its whole life if it
// never does. Closing the owner's descriptor alone therefore does not end
// ownership: the next owner of the same state is refused while any such
// duplicate exists. Release unlocks the description explicitly, which ends
// ownership at once whatever else still holds it, and only then closes.
package ownerlock

import (
	"errors"
	"os"
	"sync"
	"syscall"
)

// ErrHeld reports that another owner holds the lock now.
var ErrHeld = errors.New("held by another owner")

// Lock is held ownership. Its zero value is not usable; use Acquire.
type Lock struct {
	once sync.Once
	file *os.File
}

// Acquire takes the lock at path without waiting, creating the file if
// needed. It returns ErrHeld when another owner has it.
func Acquire(path string) (*Lock, error) { return acquire(path, os.O_CREATE|os.O_RDWR) }

// AcquireExisting is Acquire for a lock file that must already exist: it
// returns an error satisfying os.IsNotExist when no owner ever created it.
func AcquireExisting(path string) (*Lock, error) { return acquire(path, os.O_RDWR) }

func acquire(path string, flags int) (*Lock, error) {
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrHeld
		}
		return nil, err
	}
	return &Lock{file: f}, nil
}

// Release ends ownership, even while a forked process still holds a
// duplicate of the descriptor. It is safe to call more than once.
func (l *Lock) Release() error {
	var err error
	l.once.Do(func() {
		err = errors.Join(syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN), l.file.Close())
	})
	return err
}

// File is the lock's file, for owners that also record content in it.
func (l *Lock) File() *os.File { return l.file }
