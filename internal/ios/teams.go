package ios

import (
	"cmp"
	"context"
	"os/exec"
	"slices"
	"strings"

	"howett.net/plist"
)

// Team is one Apple team this Mac can sign as.
type Team struct {
	ID   string // which is printed nowhere: a person knows their team by its name
	Name string // "Ada Lovelace"
	Free bool   // a free Apple account's, whose signatures last seven days
	// Guessed is a team read from a certificate, because Xcode's own list was not there: Xcode may have no account for it.
	Guessed bool
}

// Teams is the teams of the Apple accounts in Xcode, paid ones first. Xcode keeps the list in its own settings, with each team's name and
// whether it is free, so nobody has to know a team id. It is Xcode's private setting: where it is missing, the certificates of this Mac say
// which teams there are, as they do for doctor.
func Teams(ctx context.Context) ([]Team, error) {
	if settings, err := exec.CommandContext(ctx, "/usr/bin/defaults", "export", "com.apple.dt.Xcode", "-").Output(); err == nil {
		if teams, there := teamsOfXcode(settings); there {
			return teams, nil
		}
	}
	identities, err := Identities(ctx)
	if err != nil {
		return nil, err
	}
	var teams []Team
	for _, id := range identities {
		if id.TeamID != "" {
			teams = append(teams, Team{ID: id.TeamID, Name: id.Organization, Guessed: true})
		}
	}
	return inOrder(teams), nil
}

// teamsOfXcode reads the one setting, and says whether it was there.
func teamsOfXcode(settings []byte) ([]Team, bool) {
	var all struct {
		Accounts map[string][]struct {
			TeamID string `plist:"teamID"`
			Name   string `plist:"teamName"`
			Free   bool   `plist:"isFreeProvisioningTeam"`
		} `plist:"IDEProvisioningTeamByIdentifier"`
	}
	if _, err := plist.Unmarshal(settings, &all); err != nil || all.Accounts == nil {
		return nil, false
	}
	var teams []Team
	for _, account := range all.Accounts {
		for _, t := range account {
			if t.TeamID != "" {
				teams = append(teams, Team{ID: t.TeamID, Name: t.Name, Free: t.Free})
			}
		}
	}
	return inOrder(teams), true
}

// inOrder is each team once, the paid ones first and then by name.
func inOrder(teams []Team) []Team {
	slices.SortFunc(teams, func(a, b Team) int {
		free := func(t Team) int {
			if t.Free {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(free(a), free(b)), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	seen := map[string]bool{}
	return slices.DeleteFunc(teams, func(t Team) bool {
		again := seen[t.ID]
		seen[t.ID] = true
		return again
	})
}
