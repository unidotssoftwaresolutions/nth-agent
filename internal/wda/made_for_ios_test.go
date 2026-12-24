package wda_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/wda"
)

func TestTheVersionAnXcodeCameWithIsItsSdksOwn(t *testing.T) {
	sdk := t.TempDir()
	if got := wda.MadeForIOS(sdk); got != "" {
		t.Errorf("without settings: %q", got)
	}
	for settings, want := range map[string]string{
		`<plist version="1.0"><dict><key>CanonicalName</key><string>iphoneos26.1</string><key>Version</key><string>26.1</string></dict></plist>`: "26.1",
		`<plist version="1.0"><dict><key>Version</key><string>beta</string></dict></plist>`:                                                      "",
		`<plist version="1.0"><dict/></plist>`: "",
		`no plist`:                             "",
	} {
		if err := os.WriteFile(filepath.Join(sdk, "SDKSettings.plist"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := wda.MadeForIOS(sdk); got != want {
			t.Errorf("%s: %q, want %q", settings, got, want)
		}
	}
}
