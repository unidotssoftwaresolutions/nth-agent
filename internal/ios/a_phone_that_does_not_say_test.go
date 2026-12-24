package ios

import (
	"path/filepath"
	"testing"
)

// A PHONE THAT COULD NOT BE ASKED HAS NOT SAID THAT DEVELOPER MODE IS OFF. No phone is asked here: the daemon's address leads nowhere.
func TestDeveloperModeThatCouldNotBeAskedIsAnError(t *testing.T) {
	t.Setenv("USBMUXD_SOCKET_ADDRESS", "unix://"+filepath.Join(t.TempDir(), "none"))
	if on, err := DeveloperModeOf(t.Context(), "00008140-0000C0FFEE0000A1"); on || err == nil {
		t.Errorf("%v %v", on, err)
	}
}
