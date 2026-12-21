package ios

import (
	"slices"
	"testing"
)

// Xcode's own list, in the shape it keeps it: by account, each with its teams. Accounts, names and ids are invented.
const xcodesSettings = `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>Something</key><string>else</string>
  <key>IDEProvisioningTeamByIdentifier</key><dict>
    <key>account-1</key><array>
      <dict><key>isFreeProvisioningTeam</key><true/><key>teamID</key><string>CERT8KD3M1</string><key>teamName</key><string>Ada Lovelace (Personal Team)</string><key>teamType</key><string>Personal Team</string></dict>
      <dict><key>isFreeProvisioningTeam</key><false/><key>teamID</key><string>TEAM7QZ4X2</string><key>teamName</key><string>Ada Lovelace</string><key>teamType</key><string>Individual</string></dict>
    </array>
    <key>account-2</key><array>
      <dict><key>isFreeProvisioningTeam</key><false/><key>teamID</key><string>TEAM7QZ4X2</string><key>teamName</key><string>Ada Lovelace</string></dict>
      <dict><key>teamName</key><string>without an id</string></dict>
    </array>
  </dict>
</dict></plist>`

func TestXcodesOwnListOfTeamsIsRead(t *testing.T) {
	teams, there := teamsOfXcode([]byte(xcodesSettings))
	if want := []Team{{ID: "TEAM7QZ4X2", Name: "Ada Lovelace"}, {ID: "CERT8KD3M1", Name: "Ada Lovelace (Personal Team)", Free: true}}; !there || !slices.Equal(teams, want) {
		t.Errorf("%v %+v", there, teams)
	}
	for settings, want := range map[string]bool{
		`<plist version="1.0"><dict/></plist>`: false, // an Xcode that keeps it elsewhere: the certificates are asked
		`no plist`:                             false,
		`<plist version="1.0"><dict><key>IDEProvisioningTeamByIdentifier</key><dict/></dict></plist>`: true, // an Xcode with no account, which it says
	} {
		if teams, there := teamsOfXcode([]byte(settings)); there != want || len(teams) != 0 {
			t.Errorf("%s: %v %+v", settings, there, teams)
		}
	}
}
