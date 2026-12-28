package store

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// Several windows of the app (each its own process) share one data folder.
// Everything that changes a file there takes this lock first, so that
// "read what is there, merge, write" can't interleave with another window's.
// The lock is a separate file: the data files are replaced on every save, and
// a lock on a replaced file protects nothing.

const lockFile = "vault.lock"

// lockWait is how long to wait for another window. A save holds the lock for
// milliseconds, so running out means that process is stuck.
const lockWait = 3 * time.Second

var (
	errLocked = errors.New("locked by another process")
	// ErrBusy means another window kept the data folder locked.
	ErrBusy = errors.New("another window is using the vault")
)

// lockDir locks the data folder and returns the function that unlocks it.
// Where the file system has no locks it goes on without: merging alone still
// covers everything but saves in the same few milliseconds.
func lockDir(dir string) (unlock func(), err error) {
	path := filepath.Join(dir, lockFile)
	for end := time.Now().Add(lockWait); ; time.Sleep(5 * time.Millisecond) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return func() {}, nil // the write itself will report a real problem
		}
		if err := tryLock(f); !errors.Is(err, errLocked) && (err != nil || isFile(f, path)) {
			return func() { f.Close() }, nil // closing releases the lock
		}
		f.Close()
		if time.Now().After(end) {
			return nil, ErrBusy
		}
	}
}

// sessionFile is locked by the window that keeps Data.Open, for as long as it
// runs. The system lets go of it if the app is killed.
const sessionFile = "session.lock"

// ClaimSession makes this window the one that goes back to what was open and
// keeps note of it. A second window gets false: it would open the same servers
// again.
func ClaimSession(dir string) (release func(), ok bool) {
	f, err := os.OpenFile(filepath.Join(dir, sessionFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}, true
	}
	if errors.Is(tryLock(f), errLocked) {
		f.Close()
		return nil, false
	}
	return func() { f.Close() }, true
}

// isFile reports whether f is still the file at path: Remove deletes the lock
// file, and a lock on a deleted file protects nothing.
func isFile(f *os.File, path string) bool {
	a, err := f.Stat()
	if err != nil {
		return true
	}
	b, err := os.Stat(path)
	return err == nil && os.SameFile(a, b)
}
