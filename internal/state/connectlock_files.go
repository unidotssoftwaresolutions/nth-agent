//go:build darwin || linux || windows

package state

import (
	"errors"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/private"
)

// holdFile takes private.LockFile's lock on path: an flock on macOS and Linux, an exclusive lock on the first byte on Windows. The system
// releases it when the process ends.
func holdFile(path string) (func(), error) {
	unlock, err := private.LockFile(path)
	if errors.Is(err, private.ErrLocked) {
		return nil, ErrAnotherConnect
	}
	return unlock, err
}
