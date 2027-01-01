//go:build !windows

package main

import (
	"fmt"
	"os"
)

func replaceExecutable(source, target string) error {
	temporaryPath, err := stageExecutable(source, target)
	if err != nil {
		return err
	}
	defer os.Remove(temporaryPath)

	if err := os.Rename(temporaryPath, target); err != nil {
		return fmt.Errorf("replacing current executable: %w", err)
	}
	return nil
}

func cleanupOldExecutable() {}
