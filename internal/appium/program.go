package appium

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
)

// Program is Appium's own command, as it is found on PATH.
const Program = "appium"

// Run runs a program and gives all it said. It is how this agent runs `appium` in every place that does, to ask its version and which drivers it has.
//
// APPIUM IS STARTED IN THE PERSON'S OWN HOME FOLDER, never in the folder the agent happens to have been started in. Appium reads its settings from the folder
// it is started in, and what it is asked here is about this computer and not about a project. WAS: the agent's own folder. Any other program is run where
// the agent is, as before: none of them is asked anything that a folder answers.
func Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if name == Program {
		cmd.Dir = home()
		// A folder named from where the agent is stays that folder.
		if own := os.Getenv("APPIUM_HOME"); own != "" && !filepath.IsAbs(own) {
			if whole, err := filepath.Abs(own); err == nil {
				cmd.Env = append(cmd.Environ(), "APPIUM_HOME="+whole)
			}
		}
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// home is the person's home folder, and the top of the disk where there is none: a folder is always said.
func home() string {
	if home, err := os.UserHomeDir(); err == nil && filepath.IsAbs(home) {
		if at, err := os.Stat(home); err == nil && at.IsDir() {
			return home
		}
	}
	here, _ := os.Getwd()
	return filepath.VolumeName(here) + string(filepath.Separator)
}
