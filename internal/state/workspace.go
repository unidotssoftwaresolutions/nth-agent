package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/unidotssoftwaresolutions/nth-agent/internal/inventory"
	"github.com/unidotssoftwaresolutions/nth-agent/internal/platforms"
)

// WorkspaceFile keeps the farm's latest word on which phones this workspace tests, and when it was heard, inside Folder
// (AN_AGENT_THAT_HEARS_WHAT_ITS_WORKSPACE_TESTS): connect writes it, and doctor and devices read it without connecting.
func WorkspaceFile(configDir string) string {
	return filepath.Join(Folder(configDir), "workspace-platforms")
}

// LoadWorkspace is the word kept there as it can be used at now, or none: nothing kept, a file that holds something else, or a
// word older than platforms.GoodFor.
func LoadWorkspace(configDir string, now time.Time) platforms.Heard {
	data, err := os.ReadFile(WorkspaceFile(configDir))
	if err != nil || len(data) > 1024 {
		return platforms.Heard{}
	}
	var kept platforms.Heard
	if json.Unmarshal(data, &kept) != nil {
		return platforms.Heard{}
	}
	heard := platforms.Heard{At: kept.At}
	for _, known := range platforms.All {
		for _, p := range kept.Platforms {
			if p == known {
				heard.Platforms = append(heard.Platforms, known)
				break
			}
		}
	}
	if !heard.Known(now) {
		return platforms.Heard{}
	}
	return heard
}

// KeepWorkspace keeps what the farm said at now, whole or not at all. A farm that did not say does not know now, so what was
// kept is forgotten.
func KeepWorkspace(configDir string, said []inventory.Platform, now time.Time) error {
	if len(said) == 0 {
		if err := os.Remove(WorkspaceFile(configDir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("forgetting what the workspace tests: %w", err)
		}
		return nil
	}
	data, err := json.Marshal(platforms.Heard{Platforms: said, At: now.UTC()})
	if err != nil {
		return fmt.Errorf("keeping what the workspace tests: %w", err)
	}
	if err := writeWhole(configDir, WorkspaceFile(configDir), append(data, '\n')); err != nil {
		return fmt.Errorf("keeping what the workspace tests: %w", err)
	}
	return nil
}
