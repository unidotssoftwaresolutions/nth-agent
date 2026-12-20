//go:build !darwin && !linux && !windows

package private

import "errors"

// LockFile cannot hold a lock on a system this agent does not ship for, so what needs one does not go on there.
func LockFile(string) (func(), error) {
	return nil, errors.New("this system cannot hold a file's lock")
}
