package cli

import (
	"fmt"
	"os"
	"path/filepath"
)

// resolveDataDir returns the folder given with --data-dir, or the default one.
func resolveDataDir(dir string) (string, error) {
	if dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the home folder, use --data-dir: %w", err)
	}
	return filepath.Join(home, "ghk-data"), nil
}
