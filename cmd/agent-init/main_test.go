package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wather17/Agents/internal/templates"
)

func TestRunUpgradeContinuesWhenCLISelfUpdateFails(t *testing.T) {
	target := t.TempDir()
	prompt, err := templates.Read("AGENTS.md")
	if err != nil {
		t.Fatalf("failed to read prompt template: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "GEMINI.md"), prompt, 0o644); err != nil {
		t.Fatalf("failed to create existing prompt: %v", err)
	}

	originalUpdateCLI, originalVersion := updateCLI, Version
	Version = "v0.5.0"
	originalCommandLine := flag.CommandLine
	originalArgs := os.Args
	t.Cleanup(func() {
		updateCLI, Version = originalUpdateCLI, originalVersion
		flag.CommandLine = originalCommandLine
		os.Args = originalArgs
	})

	updateCLI = func(string) (bool, error) {
		return false, errors.New("network unavailable")
	}
	flag.CommandLine = flag.NewFlagSet("agent-init", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args = []string{"agent-init", "upgrade", "--path", target, "--no-commit"}

	if err := runUpgradeCommand(); err != nil {
		t.Fatalf("upgrade should continue when self-update fails: %v", err)
	}

	for _, path := range []string{
		filepath.Join(target, ".agents", "skills", "audit-issues", "SKILL.md"),
		filepath.Join(target, ".agents", "skills", "refine-issues", "SKILL.md"),
		filepath.Join(target, ".agents", "skills", "autonomous-batch", "SKILL.md"),
		filepath.Join(target, ".agents", "skills", "project-docs", "SKILL.md"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("upgrade should install %s using current embedded templates: %v", path, err)
		}
	}
}

func TestRunUpgradeRelaunchesAfterSuccessfulSelfUpdate(t *testing.T) {
	target := t.TempDir()

	originalUpdateCLI, originalVersion := updateCLI, Version
	Version = "v0.5.0"
	originalRelaunchUpgrade := relaunchUpgrade
	originalCommandLine := flag.CommandLine
	originalArgs := os.Args
	t.Cleanup(func() {
		updateCLI, Version = originalUpdateCLI, originalVersion
		relaunchUpgrade = originalRelaunchUpgrade
		flag.CommandLine = originalCommandLine
		os.Args = originalArgs
	})

	updated := false
	relaunched := false
	updateCLI = func(string) (bool, error) {
		updated = true
		return true, nil
	}
	relaunchUpgrade = func() error {
		relaunched = true
		return nil
	}
	flag.CommandLine = flag.NewFlagSet("agent-init", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args = []string{"agent-init", "upgrade", "--path", target, "--no-commit"}
	t.Setenv(skipSelfUpdateEnv, "")

	if err := runUpgradeCommand(); err != nil {
		t.Fatalf("upgrade should relaunch after self-update: %v", err)
	}
	if !updated {
		t.Error("upgrade should attempt to update the CLI")
	}
	if !relaunched {
		t.Error("upgrade should relaunch the updated CLI")
	}
}

func TestRunUpgradeWithForceSharedUpdatesSharedScript(t *testing.T) {
	target := t.TempDir()
	prompt, err := templates.Read("AGENTS.md")
	if err != nil {
		t.Fatalf("failed to read prompt template: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "GEMINI.md"), prompt, 0o644); err != nil {
		t.Fatalf("failed to create existing prompt: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(target, "scripts"), 0o755); err != nil {
		t.Fatalf("failed to create scripts directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "scripts", "sync-issues.sh"), []byte("custom"), 0o755); err != nil {
		t.Fatalf("failed to customize sync-issues.sh: %v", err)
	}

	originalUpdateCLI, originalVersion := updateCLI, Version
	Version = "v0.5.0"
	originalCommandLine := flag.CommandLine
	originalArgs := os.Args
	t.Cleanup(func() {
		updateCLI, Version = originalUpdateCLI, originalVersion
		flag.CommandLine = originalCommandLine
		os.Args = originalArgs
	})

	updateCLI = func(string) (bool, error) {
		return false, errors.New("network unavailable")
	}
	flag.CommandLine = flag.NewFlagSet("agent-init", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args = []string{"agent-init", "upgrade", "--path", target, "--no-commit", "--force-shared"}

	if err := runUpgradeCommand(); err != nil {
		t.Fatalf("upgrade with --force-shared should succeed: %v", err)
	}

	expected, err := templates.Read("scripts/sync-issues.sh")
	if err != nil {
		t.Fatalf("failed to read sync-issues.sh template: %v", err)
	}
	actual, err := os.ReadFile(filepath.Join(target, "scripts", "sync-issues.sh"))
	if err != nil {
		t.Fatalf("failed to read updated sync-issues.sh: %v", err)
	}
	if string(actual) != string(expected) {
		t.Error("--force-shared should update sync-issues.sh to the template")
	}
}

func TestRunInstallCommitsOnlyManagedFiles(t *testing.T) {
	for _, withHead := range []bool{false, true} {
		name := "initial commit"
		if withHead {
			name = "existing head"
		}
		t.Run(name, func(t *testing.T) {
			target := newCLIRepository(t)
			if withHead {
				runGit(t, target, "commit", "--allow-empty", "-m", "initial")
			}
			stageDraft(t, target)

			if err := runInstall("codex", target, false, false); err != nil {
				t.Fatal(err)
			}
			files := runGit(t, target, "show", "--format=", "--name-only", "HEAD")
			wantFiles := ".agent-init.json\n.agents/skills/audit-issues/SKILL.md\n.agents/skills/autonomous-batch/SKILL.md\n.agents/skills/project-docs/SKILL.md\n.agents/skills/refine-issues/SKILL.md\n.agents/skills/swarm-autonomous-batch/SKILL.md\n.gitignore\nAGENTS.md\ndocs/README.md\nscripts/sync-issues.sh"
			if files != wantFiles {
				t.Fatalf("unexpected committed files: %q, want %q", files, wantFiles)
			}
			assertDraftStaged(t, target)

			head := runGit(t, target, "rev-parse", "HEAD")
			if err := os.WriteFile(filepath.Join(target, "scratch.txt"), []byte("scratch"), 0o644); err != nil {
				t.Fatal(err)
			}
			status := runGit(t, target, "status", "--porcelain")
			if err := runInstall("codex", target, false, false); err != nil {
				t.Fatal(err)
			}
			if runGit(t, target, "rev-parse", "HEAD") != head || runGit(t, target, "status", "--porcelain") != status {
				t.Fatal("reinstallation changed the commit or unrelated work")
			}
		})
	}
}

func TestRunUpgradeCommitsOnlyManagedFiles(t *testing.T) {
	target := newCLIRepository(t)
	if err := runInstall("codex", target, false, false); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(target, "scripts", "sync-issues.sh")
	if err := os.WriteFile(script, []byte("previous version"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, target, "add", "scripts/sync-issues.sh")
	runGit(t, target, "commit", "-m", "previous script")
	stageDraft(t, target)

	t.Setenv(skipSelfUpdateEnv, "1")
	originalArgs := os.Args
	originalCommandLine := flag.CommandLine
	t.Cleanup(func() {
		os.Args = originalArgs
		flag.CommandLine = originalCommandLine
	})
	flag.CommandLine = flag.NewFlagSet("agent-init", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args = []string{"agent-init", "upgrade", "--path", target, "--force-shared"}
	if err := runUpgradeCommand(); err != nil {
		t.Fatal(err)
	}
	if files := runGit(t, target, "show", "--format=", "--name-only", "HEAD"); files != "scripts/sync-issues.sh" {
		t.Fatalf("unexpected committed files: %q", files)
	}
	assertDraftStaged(t, target)
}

func newCLIRepository(t *testing.T) string {
	t.Helper()
	target := t.TempDir()
	runGit(t, target, "init", "-q")
	runGit(t, target, "config", "user.name", "Agent Init Test")
	runGit(t, target, "config", "user.email", "agent-init@example.test")
	runGit(t, target, "config", "commit.gpgsign", "false")
	return target
}

func stageDraft(t *testing.T, target string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(target, "rascunho.txt"), []byte("staged draft"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, target, "add", "rascunho.txt")
	if err := os.WriteFile(filepath.Join(target, "rascunho.txt"), []byte("working draft"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertDraftStaged(t *testing.T, target string) {
	t.Helper()
	if staged := runGit(t, target, "diff", "--cached", "--name-only"); staged != "rascunho.txt" {
		t.Fatalf("unexpected staged files: %q", staged)
	}
	if content := runGit(t, target, "show", ":rascunho.txt"); content != "staged draft" {
		t.Fatalf("unexpected staged draft content: %q", content)
	}
	data, err := os.ReadFile(filepath.Join(target, "rascunho.txt"))
	if err != nil || string(data) != "working draft" {
		t.Fatalf("unexpected working draft content: %q, %v", data, err)
	}
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}
