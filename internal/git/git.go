// Package git provides helpers to interact with a git repository.
package git

import (
	"errors"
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
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	gitDir := strings.TrimSpace(string(out))
	return filepath.IsAbs(gitDir) || filepath.IsLocal(gitDir)
}

// IsIgnored reports whether Git excludes the given path inside the repository.
func IsIgnored(path, file string) (bool, error) {
	cmd := exec.Command("git", "check-ignore", "--quiet", "--", file)
	cmd.Dir = path
	if out, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return false, nil
		}
		return false, fmt.Errorf("checking Git ignore for %q: %w: %s", file, err, strings.TrimSpace(string(out)))
	}
	return true, nil
}

// IsDirty reports whether the repository at path has any staged, unstaged, or
// untracked changes.
func IsDirty(path string) (bool, error) {
	cmd := exec.Command("git", "status", "--porcelain", "--untracked-files=all")
	cmd.Dir = path
	out, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("running git status: %w", err)
	}
	return len(strings.TrimSpace(string(out))) > 0, nil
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
