package state

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// PlatformsFile is the file that keeps which phones this computer is for, inside Folder: one word, the one a person types
// (AN_AGENT_ANYONE_CAN_SET_UP).
func PlatformsFile(configDir string) string { return filepath.Join(Folder(configDir), "platforms") }

// LoadPlatforms is the word kept there, or "" when there is none. Whether it is a word the agent knows is the caller's to
// say: a file that holds anything else is no answer.
func LoadPlatforms(configDir string) string {
	data, err := os.ReadFile(PlatformsFile(configDir))
	if err != nil || len(data) > 64 {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// SavePlatforms keeps word, whole or not at all.
func SavePlatforms(configDir, word string) error {
	if err := writeWhole(configDir, PlatformsFile(configDir), []byte(word+"\n")); err != nil {
		return fmt.Errorf("keeping the choice: %w", err)
	}
	return nil
}

// writeWhole puts data in path, a file of Folder, whole or not at all: written beside it, then renamed over it.
func writeWhole(configDir, path string, data []byte) error {
	dir := Folder(configDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
