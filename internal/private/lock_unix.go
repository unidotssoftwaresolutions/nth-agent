//go:build darwin || linux

package private

import (
	"errors"
	"os"
	"syscall"
)

// LockFile opens path (making it, private) and takes an flock on it, or answers ErrLocked when somebody else holds it. The system lets the
// lock go when the file closes, and when the process ends — a crash never leaves it held. unlock releases it and closes the file.
func LockFile(path string) (unlock func(), err error) {
	// O_NOFOLLOW: a link left at the lock's name is refused, never followed.
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, errors.New("a lock must be a regular file: " + path)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
	}, nil
}
