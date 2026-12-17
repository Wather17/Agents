package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Wather17/Agents/internal/templates"
)

func TestRunUpgradeRecursiveSkipsDirtyAndUpdatesCleanOnce(t *testing.T) {
	root := t.TempDir()

	// Repo 1 (clean, outdated skill): should be upgraded and committed.
	repoClean := newRepoAt(t, filepath.Join(root, "clean-repo"))
	if err := runInstall("codex", repoClean, false, false); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(repoClean, ".agents", "skills", "audit-issues", "SKILL.md")
	if err := os.WriteFile(skillPath, []byte("outdated"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repoClean, "add", skillPath)
	runGit(t, repoClean, "commit", "-m", "outdate skill")
	beforeCleanHead := runGit(t, repoClean, "rev-parse", "HEAD")

	// Repo 2 (dirty working tree, nested depth 2): should be skipped untouched.
	repoDirty := newRepoAt(t, filepath.Join(root, "org", "dirty-repo"))
	if err := runInstall("codex", repoDirty, false, false); err != nil {
		t.Fatal(err)
	}
	dirtySkill := filepath.Join(repoDirty, ".agents", "skills", "audit-issues", "SKILL.md")
	if err := os.WriteFile(dirtySkill, []byte("dirty local"), 0o644); err != nil {
		t.Fatal(err)
	}
	beforeDirtyHead := runGit(t, repoDirty, "rev-parse", "HEAD")

	// Secondary worktree from repoClean: must be skipped by discovery.
	wtDir := filepath.Join(root, "clean-repo-wt")
	runGit(t, repoClean, "worktree", "add", "-b", "wt-branch", wtDir)

	// Third-party repo without manifest/markers: must be ignored.
	thirdParty := newRepoAt(t, filepath.Join(root, "third-party"))
	if err := os.WriteFile(filepath.Join(thirdParty, "AGENTS.md"), []byte("# Custom third-party\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	originalUpdateCLI, originalVersion := updateCLI, Version
	Version = "v1.0.0"
	updateCalls := 0
	updateCLI = func(string) (bool, error) {
		updateCalls++
		return false, nil
	}
	t.Cleanup(func() { updateCLI, Version = originalUpdateCLI, originalVersion })
	t.Setenv(skipSelfUpdateEnv, "")

	// First run --dry-run: zero changes on clean-repo, 1 selfUpdate call.
	invokeMain(t, "upgrade", "-r", "--depth", "2", "--dry-run", "--path", root)
	if updateCalls != 1 {
		t.Fatalf("expected 1 self-update call in recursive dry-run, got %d", updateCalls)
	}
	if data, err := os.ReadFile(skillPath); err != nil || string(data) != "outdated" {
		t.Fatalf("dry-run changed clean-repo skill: %q, %v", data, err)
	}
	if runGit(t, repoClean, "rev-parse", "HEAD") != beforeCleanHead {
		t.Fatal("dry-run created a commit")
	}

	// Real recursive run: upgrades & commits clean-repo, skips dirty-repo.
	invokeMain(t, "upgrade", "--recursive", "--depth", "2", "--path", root)
	if updateCalls != 2 {
		t.Fatalf("expected 1 self-update call per recursive invocation, got %d", updateCalls)
	}

	expectedSkill, err := templates.Read(".agents/skills/audit-issues/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(skillPath); err != nil || string(data) != string(expectedSkill) {
		t.Fatalf("recursive upgrade did not update clean-repo skill: %v", err)
	}
	if runGit(t, repoClean, "rev-parse", "HEAD") == beforeCleanHead {
		t.Fatal("recursive upgrade did not commit clean-repo")
	}
	if pending := runGit(t, repoClean, "status", "--porcelain"); pending != "" {
		t.Fatalf("clean-repo left uncommitted changes: %q", pending)
	}

	// Dirty repo and third-party repo must remain untouched.
	if data, err := os.ReadFile(dirtySkill); err != nil || string(data) != "dirty local" {
		t.Fatalf("dirty-repo was modified: %q, %v", data, err)
	}
	if runGit(t, repoDirty, "rev-parse", "HEAD") != beforeDirtyHead {
		t.Fatal("dirty-repo HEAD changed")
	}
	if data, err := os.ReadFile(filepath.Join(thirdParty, "AGENTS.md")); err != nil || string(data) != "# Custom third-party\n" {
		t.Fatalf("third-party repo was modified: %q, %v", data, err)
	}
}

func newRepoAt(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.name", "Agent Init Test")
	runGit(t, dir, "config", "user.email", "agent-init@example.test")
	runGit(t, dir, "config", "commit.gpgsign", "false")
	return dir
}
