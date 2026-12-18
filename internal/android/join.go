package android

import (
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// Join is filepath.Join with the separator of the system w describes, not of the system this program runs on. The two
// differ only when a test makes a computer up: filepath.Join asked a made-up Mac for \sdk\platform-tools\adb on a Windows
// host, and the Mac held no such file. EVERY path built from a Where goes through here
// (TestNoPathOfAMadeUpComputerIsJoinedByTheHost).
//
// On the system it describes it IS filepath.Join, so a real computer is read exactly as before. A made-up Windows computer
// is read by drive paths (C:\…); a share (\\server\…) is not spelled for one.
func (w Where) Join(parts ...string) string {
	if w.System == runtime.GOOS {
		return filepath.Join(parts...)
	}
	if w.System != "windows" {
		return path.Join(parts...)
	}
	// Windows reads / and \ alike, and writes \.
	slashed := make([]string, len(parts))
	for i, part := range parts {
		slashed[i] = strings.ReplaceAll(part, `\`, "/")
	}
	return strings.ReplaceAll(path.Join(slashed...), "/", `\`)
}
