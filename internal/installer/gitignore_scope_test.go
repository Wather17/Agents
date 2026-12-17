package installer

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Wather17/Agents/internal/templates"
)

func TestInstallGitignoreIsScopedToTarget(t *testing.T) {
	for _, installDir := range []string{".", "component"} {
		t.Run(installDir, func(t *testing.T) {
			repo := t.TempDir()
			git := exec.Command("git", "init", "-q", repo)
			if out, err := git.CombinedOutput(); err != nil {
				t.Fatalf("init: %v\n%s", err, out)
			}
			target := filepath.Join(repo, installDir)
			if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatal(err)
			}
			ignore := filepath.Join(target, ".gitignore")
			if err := os.WriteFile(ignore, nil, 0o644); err != nil {
				t.Fatal(err)
			}

			if _, _, err := Install(Options{TargetPath: target, Agent: templates.Codex}); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{
				"issues/cache.md",
				".agent-init-backups/prompt.bak",
			} {
				checkIgnored(t, repo, filepath.ToSlash(filepath.Join(installDir, name)), true)
				checkIgnored(t, repo, filepath.ToSlash(filepath.Join(installDir, "subdir", name)), false)
				if installDir != "." {
					checkIgnored(t, repo, name, false)
				}
			}
			for _, tracked := range []string{
				"AGENTS.md", ".agent-init.json",
				".agents/skills/audit-issues/SKILL.md",
			} {
				checkIgnored(t, repo, filepath.ToSlash(filepath.Join(installDir, tracked)), false)
			}
			before, err := os.ReadFile(ignore)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := Install(Options{TargetPath: target, Agent: templates.Codex}); err != nil {
				t.Fatal(err)
			}
			if _, _, err := Upgrade(target); err != nil {
				t.Fatal(err)
			}
			if after, err := os.ReadFile(ignore); err != nil || !bytes.Equal(after, before) {
				t.Fatalf("reinstall or upgrade changed .gitignore: %q, %v", after, err)
			}
		})
	}
}

func checkIgnored(t *testing.T, repo, path string, want bool) {
	t.Helper()
	cmd := exec.Command("git", "check-ignore", "--", path)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Fatalf("git check-ignore %s: %v\n%s", path, err, out)
		}
	}
	if got := err == nil; got != want {
		t.Errorf("ignored %q = %t, want %t", path, got, want)
	}
}
