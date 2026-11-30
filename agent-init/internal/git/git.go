// Package git provides helpers to interact with a git repository.
package git

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// IsRepository returns true if the given path is inside a git repository.
func IsRepository(path string) bool {
	cmd := exec.Command("git", "rev-parse", "--git-dir")
	cmd.Dir = path
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	gitDir := strings.TrimSpace(string(out))
	return filepath.IsAbs(gitDir) || filepath.IsLocal(gitDir)
}

// HasChanges returns true if any of the given paths has uncommitted changes.
func HasChanges(path string, files []string) (bool, error) {
	if len(files) == 0 {
		return false, nil
	}
	cmd := exec.Command("git", append([]string{"--literal-pathspecs", "status", "--porcelain", "--untracked-files=all", "--"}, files...)...)
	cmd.Dir = path
	out, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("running git status: %w", err)
	}
	return len(strings.TrimSpace(string(out))) > 0, nil
}

// Commit creates a commit with the given files using a Conventional Commit message.
func Commit(path string, files []string, message string) error {
	if len(files) == 0 {
		return nil
	}
	if message == "" {
		message = "chore(agent-init): add agent configuration and issue sync script"
	}

	cmd := exec.Command("git", append([]string{"--literal-pathspecs", "add", "--"}, files...)...)
	cmd.Dir = path
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git add failed: %w", err)
	}

	cmd = exec.Command("git", append([]string{"--literal-pathspecs", "commit", "--only", "-m", message, "--"}, files...)...)
	cmd.Dir = path
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git commit failed: %w", err)
	}

	return nil
}
