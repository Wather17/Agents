//go:build windows

package main

import "os"

func replaceExecutable(source, target string) error {
	temporaryPath, err := stageExecutable(source, target)
	if err != nil {
		return err
	}
	defer os.Remove(temporaryPath)

	return renameAsideExecutable(temporaryPath, target, os.Getpid(), os.Rename, os.Remove)
}

func cleanupOldExecutable() {
	exePath, err := currentExecutablePath()
	if err != nil {
		return
	}
	cleanupOldExecutablesFor(exePath)
}
