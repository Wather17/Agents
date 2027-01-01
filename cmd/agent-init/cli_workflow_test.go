package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCLIInstallCommitFlags(t *testing.T) {
	for _, tc := range []struct {
		name        string
		flags       []string
		wantTracked string
	}{
		{"automatic commit", nil, ".agent-init.json\n.agents/skills/audit-issues/SKILL.md\n.agents/skills/autonomous-batch/SKILL.md\n.agents/skills/project-docs/SKILL.md\n.agents/skills/refine-issues/SKILL.md\n.agents/skills/swarm-autonomous-batch/SKILL.md\n.gitignore\nAGENTS.md\ndocs/README.md\nscripts/sync-issues.sh"},
		{"no commit", []string{"--no-commit"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newCLIRepository(t)
			invokeMain(t, append([]string{"--agent", "codex", "--path", repo}, tc.flags...)...)
			if paths := runGit(t, repo, "ls-files"); paths != tc.wantTracked {
				t.Fatalf("tracked files: %q, want %q", paths, tc.wantTracked)
			}
			for _, path := range []string{"AGENTS.md", "docs/README.md", "scripts/sync-issues.sh", ".agent-init.json"} {
				if _, err := os.Stat(filepath.Join(repo, path)); err != nil {
					t.Fatalf("installation did not create %s: %v", path, err)
				}
			}
			if len(tc.flags) != 0 {
				if commits := runGit(t, repo, "rev-list", "--all", "--count"); commits != "0" {
					t.Fatalf("--no-commit created %s commits", commits)
				}
				if state := runGit(t, repo, "status", "--short", "--", "docs/README.md"); state != "?? docs/README.md" {
					t.Fatalf("no-commit status for docs index: %q", state)
				}
			} else if paths := runGit(t, repo, "show", "--format=", "--name-only", "HEAD"); paths != tc.wantTracked {
				t.Fatalf("unexpected paths in installation commit: %q", paths)
			}
		})
	}
}

func TestCLIAppliesLocalTemplates(t *testing.T) {
	repo := newCLIRepository(t)
	invokeMain(t, "--agent", "codex", "--path", repo, "--no-commit")
	skill := filepath.Join(repo, ".agents", "skills", "project-docs", "SKILL.md")
	if err := os.Remove(skill); err != nil {
		t.Fatal(err)
	}
	previousUpdate, previousVersion := updateCLI, Version
	Version = "v1.2.2"
	t.Setenv(skipSelfUpdateEnv, "")
	updateCLI = func(string) (bool, error) {
		t.Fatal("--no-self-update attempted a release lookup")
		return false, nil
	}
	t.Cleanup(func() { updateCLI, Version = previousUpdate, previousVersion })

	invokeMain(t, "upgrade", "--no-self-update", "--path", repo, "--no-commit")
	if _, err := os.Stat(skill); err != nil {
		t.Fatalf("local upgrade did not restore the missing skill: %v", err)
	}
}

func TestCLIUpdatesAndRelaunchesWithFixtureRelease(t *testing.T) {
	const oldVersion, newVersion = "v1.2.2", "v1.2.3"
	fx := prepareReleaseFixture(t, newVersion)
	dir := filepath.Dir(fx.target)
	binName := "agent-init"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binary := filepath.Join(dir, binName)
	previous := buildCLIFixture(t, binary, oldVersion, fx.server.URL)
	replacement := filepath.Join(dir, "new-release")
	replacementBytes := buildCLIFixture(t, replacement, newVersion, fx.server.URL)
	fx.setAssetBytes(replacementBytes)
	t.Setenv(skipSelfUpdateEnv, "")

	t.Run("checksum mismatch", func(t *testing.T) {
		fx.clearCalls()
		fx.setBadChecksum(true)
		output, err := executeCLIFixture(t, binary, "update")
		if err == nil || !strings.Contains(output, "checksum mismatch") {
			t.Fatalf("expected a checksum error, got %v\n%s", err, output)
		}
		requireCLIBinary(t, binary, previous)
		assertCalls(t, fx.calls(), []string{"view", "download " + fx.asset, "download checksums.txt"})
	})

	t.Run("newer release", func(t *testing.T) {
		fx.clearCalls()
		fx.setBadChecksum(false)
		output, err := executeCLIFixture(t, binary, "update")
		if err != nil || !strings.Contains(output, "Update complete") {
			t.Fatalf("update failed: %v\n%s", err, output)
		}
		requireCLIBinary(t, binary, replacementBytes)
		assertCalls(t, fx.calls(), []string{"view", "download " + fx.asset, "download checksums.txt"})
		if output, err := executeCLIFixture(t, binary, "version"); err != nil || strings.TrimSpace(output) != "agent-init "+newVersion {
			t.Fatalf("unexpected installed version: %v\n%s", err, output)
		}
	})

	t.Run("same release", func(t *testing.T) {
		fx.clearCalls()
		output, err := executeCLIFixture(t, binary, "update")
		if err != nil || !strings.Contains(output, "is up to date") {
			t.Fatalf("equal-version update failed: %v\n%s", err, output)
		}
		requireCLIBinary(t, binary, replacementBytes)
		assertCalls(t, fx.calls(), []string{"view"})
	})

	t.Run("upgrade relaunch", func(t *testing.T) {
		fx.clearCalls()
		if err := os.WriteFile(binary, previous, 0o755); err != nil {
			t.Fatal(err)
		}
		repo := newCLIRepository(t)
		if output, err := executeCLIFixture(t, binary, "--agent", "codex", "--path", repo, "--no-commit"); err != nil {
			t.Fatalf("preparing project: %v\n%s", err, output)
		}
		projectSkill := filepath.Join(repo, ".agents", "skills", "project-docs", "SKILL.md")
		if err := os.Remove(projectSkill); err != nil {
			t.Fatal(err)
		}
		output, err := executeCLIFixture(t, binary, "upgrade", "--path", repo, "--no-commit")
		if err != nil || strings.Count(output, "Applying templates with agent-init "+newVersion+".") != 1 {
			t.Fatalf("expected one upgrade using the new binary: %v\n%s", err, output)
		}
		if _, err := os.Stat(projectSkill); err != nil {
			t.Fatalf("relaunched CLI did not apply the templates: %v", err)
		}
		requireCLIBinary(t, binary, replacementBytes)
		assertCalls(t, fx.calls(), []string{"view", "download " + fx.asset, "download checksums.txt"})
	})
}

func invokeMain(t *testing.T, args ...string) {
	t.Helper()
	previousArgs, previousFlags := os.Args, flag.CommandLine
	defer func() { os.Args, flag.CommandLine = previousArgs, previousFlags }()
	os.Args = append([]string{"agent-init"}, args...)
	flag.CommandLine = flag.NewFlagSet("agent-init", flag.ExitOnError)
	flag.CommandLine.SetOutput(io.Discard)
	main()
}

func buildCLIFixture(t *testing.T, path, version, apiBaseURL string) []byte {
	t.Helper()
	ldflags := fmt.Sprintf("-X main.Version=%s -X main.releaseAPIBaseURL=%s", version, apiBaseURL)
	if output, err := exec.Command("go", "build", "-ldflags", ldflags, "-o", path, ".").CombinedOutput(); err != nil {
		t.Fatalf("building CLI fixture: %v\n%s", err, output)
	}
	binary, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return binary
}

func executeCLIFixture(t *testing.T, path string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, path, args...).CombinedOutput()
	return string(output), err
}

func requireCLIBinary(t *testing.T, path string, want []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, want) {
		t.Fatalf("unexpected executable bytes at %s: %v", path, err)
	}
}
