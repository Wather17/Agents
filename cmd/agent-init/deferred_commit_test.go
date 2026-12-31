package main

import (
	"flag"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestInstallFinishesDeferredCommit(t *testing.T) {
	target := newCLIRepository(t)
	runGit(t, target, "commit", "--allow-empty", "-m", "initial")
	before := runGit(t, target, "rev-parse", "HEAD")
	if err := runInstall("codex", target, false, true); err != nil {
		t.Fatal(err)
	}
	if after := runGit(t, target, "rev-parse", "HEAD"); after != before {
		t.Fatal("--no-commit created a commit")
	}
	if files := runGit(t, target, "ls-files"); files != "" {
		t.Fatalf("--no-commit staged files: %q", files)
	}

	if err := runInstall("codex", target, false, false); err != nil {
		t.Fatal(err)
	}
	wantTracked := ".agent-init.json\n.agents/skills/audit-issues/SKILL.md\n.agents/skills/autonomous-batch/SKILL.md\n.agents/skills/project-docs/SKILL.md\n.agents/skills/refine-issues/SKILL.md\n.agents/skills/swarm-autonomous-batch/SKILL.md\n.gitignore\nAGENTS.md\nscripts/sync-issues.sh"
	if files := runGit(t, target, "ls-files"); files != wantTracked {
		t.Fatalf("unexpected tracked files: %q, want %q", files, wantTracked)
	}
	committed := runGit(t, target, "rev-parse", "HEAD")
	if err := runInstall("codex", target, false, false); err != nil {
		t.Fatal(err)
	}
	if after := runGit(t, target, "rev-parse", "HEAD"); after != committed {
		t.Fatal("identical reinstallation created another commit")
	}
}

func TestUpgradeFinishesDeferredSharedCommitOnlyWhenRequested(t *testing.T) {
	target := newCLIRepository(t)
	if err := runInstall("codex", target, false, false); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(target, "scripts", "sync-issues.sh")
	if err := os.WriteFile(script, []byte("previous script"), 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, target, "add", "scripts/sync-issues.sh")
	runGit(t, target, "commit", "-m", "previous script")
	before := runGit(t, target, "rev-parse", "HEAD")

	t.Setenv(skipSelfUpdateEnv, "1")
	runUpgradeForTest(t, target, "--force-shared", "--no-commit")
	runUpgradeForTest(t, target)
	if after := runGit(t, target, "rev-parse", "HEAD"); after != before {
		t.Fatal("upgrade committed a script without permission")
	}
	if paths := runGit(t, target, "diff", "--name-only"); paths != "scripts/sync-issues.sh" {
		t.Fatalf("expected the script to remain pending, got %q", paths)
	}

	runUpgradeForTest(t, target, "--force-shared")
	if files := runGit(t, target, "show", "--format=", "--name-only", "HEAD"); files != "scripts/sync-issues.sh" {
		t.Fatalf("unexpected committed files: %q", files)
	}
	if pending := runGit(t, target, "status", "--porcelain"); pending != "" {
		t.Fatalf("upgrade left pending files: %q", pending)
	}
}

func TestInstallRespectsProjectIgnoreForSharedScript(t *testing.T) {
	target := newCLIRepository(t)
	if err := os.WriteFile(filepath.Join(target, ".gitignore"), []byte("/scripts/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runInstall("codex", target, false, true); err != nil {
		t.Fatal(err)
	}
	if err := runInstall("codex", target, false, false); err != nil {
		t.Fatal(err)
	}
	wantTracked := ".agent-init.json\n.agents/skills/audit-issues/SKILL.md\n.agents/skills/autonomous-batch/SKILL.md\n.agents/skills/project-docs/SKILL.md\n.agents/skills/refine-issues/SKILL.md\n.agents/skills/swarm-autonomous-batch/SKILL.md\n.gitignore\nAGENTS.md"
	if files := runGit(t, target, "ls-files"); files != wantTracked {
		t.Fatalf("unexpected tracked files: %q, want %q", files, wantTracked)
	}
}

func TestUpgradeCommitsTrackedLegacyDeletionsAndIgnoresUntracked(t *testing.T) {
	target := newCLIRepository(t)
	if err := runInstall("codex", target, false, false); err != nil {
		t.Fatal(err)
	}

	trackedLegacy := filepath.Join(target, ".agents", "skills", "refine-issues.md")
	if err := os.WriteFile(trackedLegacy, []byte("legacy tracked skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, target, "add", ".agents/skills/refine-issues.md")
	runGit(t, target, "commit", "-m", "add legacy tracked skill")

	untrackedLegacy := filepath.Join(target, ".agents", "skills", "autonomous-batch.md")
	if err := os.WriteFile(untrackedLegacy, []byte("legacy untracked skill"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv(skipSelfUpdateEnv, "1")

	// --dry-run must leave both legacy files untouched.
	runUpgradeForTest(t, target, "--dry-run")
	if _, err := os.Stat(trackedLegacy); err != nil {
		t.Fatalf("--dry-run removed tracked legacy file: %v", err)
	}
	if _, err := os.Stat(untrackedLegacy); err != nil {
		t.Fatalf("--dry-run removed untracked legacy file: %v", err)
	}

	runUpgradeForTest(t, target)
	if _, err := os.Stat(trackedLegacy); !os.IsNotExist(err) {
		t.Fatalf("expected tracked legacy file to be removed, err=%v", err)
	}
	if _, err := os.Stat(untrackedLegacy); !os.IsNotExist(err) {
		t.Fatalf("expected untracked legacy file to be removed, err=%v", err)
	}
	if pending := runGit(t, target, "status", "--porcelain"); pending != "" {
		t.Fatalf("upgrade left uncommitted legacy deletions: %q", pending)
	}
	if committed := runGit(t, target, "show", "--format=", "--name-status", "HEAD"); committed != "D\t.agents/skills/refine-issues.md" {
		t.Fatalf("expected legacy deletion in HEAD commit, got %q", committed)
	}
}

func runUpgradeForTest(t *testing.T, target string, args ...string) {
	t.Helper()
	previousFlags, previousArgs := flag.CommandLine, os.Args
	defer func() {
		flag.CommandLine, os.Args = previousFlags, previousArgs
	}()
	flag.CommandLine = flag.NewFlagSet("agent-init", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args = append([]string{"agent-init", "upgrade", "--path", target}, args...)
	if err := runUpgradeCommand(); err != nil {
		t.Fatal(err)
	}
}
