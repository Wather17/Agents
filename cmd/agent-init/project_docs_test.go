package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstallBootstrapsProjectDocs(t *testing.T) {
	for _, noCommit := range []bool{false, true} {
		name := "automatic commit"
		if noCommit {
			name = "no commit"
		}
		t.Run(name, func(t *testing.T) {
			target := newCLIRepository(t)
			if err := runInstall("codex", target, false, noCommit); err != nil {
				t.Fatal(err)
			}
			if _, err := os.ReadFile(filepath.Join(target, "docs", "README.md")); err != nil {
				t.Fatal(err)
			}
			if noCommit {
				if state := runGit(t, target, "status", "--short", "--untracked-files=all", "--", "docs/README.md"); state != "?? docs/README.md" {
					t.Fatalf("unexpected status for docs index: %q", state)
				}
			} else {
				runGit(t, target, "ls-files", "--error-unmatch", "docs/README.md")
			}
		})
	}
}

func TestInstallPreservesExistingProjectDocs(t *testing.T) {
	target := newCLIRepository(t)
	path := filepath.Join(target, "docs", "README.md")
	if err := os.Mkdir(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte("# Manual do projeto\n")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := runInstall("codex", target, false, false); err != nil {
		t.Fatal(err)
	}
	if err := runInstall("codex", target, true, false); err != nil {
		t.Fatal(err)
	}
	if err := runInstall("claude", target, false, false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != string(content) {
		t.Fatalf("project documentation changed: %q, %v", data, err)
	}
	if paths := runGit(t, target, "ls-files", "--", "docs"); paths != "" {
		t.Fatalf("installation committed existing project documentation: %q", paths)
	}
}

func TestInstallLeavesIgnoredDocsPathAbsent(t *testing.T) {
	for _, rule := range []string{"/docs/", "/docs/README.md"} {
		t.Run(rule, func(t *testing.T) {
			target := newCLIRepository(t)
			if err := os.WriteFile(filepath.Join(target, ".gitignore"), []byte(rule+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := runInstall("codex", target, false, false); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(target, "docs")); !os.IsNotExist(err) {
				t.Fatalf("expected docs to remain absent: %v", err)
			}
			if paths := runGit(t, target, "ls-files", "--", "docs"); paths != "" {
				t.Fatalf("installation committed ignored project docs: %q", paths)
			}
		})
	}
}

func TestUpgradeDistributesProjectDocsSkillAndPreservesDocs(t *testing.T) {
	for _, tc := range []struct {
		name        string
		forceShared bool
		hasDocs     bool
	}{
		{name: "standard with existing docs", hasDocs: true},
		{name: "force-shared without docs", forceShared: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := newCLIRepository(t)
			if err := runInstall("codex", target, false, true); err != nil {
				t.Fatal(err)
			}
			docs := filepath.Join(target, "docs")
			index := filepath.Join(docs, "README.md")
			if tc.hasDocs {
				if err := os.WriteFile(index, []byte("project guide"), 0o644); err != nil {
					t.Fatal(err)
				}
			} else if err := os.RemoveAll(docs); err != nil {
				t.Fatal(err)
			}
			skill := filepath.Join(target, ".agents", "skills", "project-docs", "SKILL.md")
			if err := os.Remove(skill); err != nil {
				t.Fatal(err)
			}
			prompt := filepath.Join(target, "AGENTS.md")
			if err := os.WriteFile(prompt, []byte("previous prompt"), 0o644); err != nil {
				t.Fatal(err)
			}

			t.Setenv(skipSelfUpdateEnv, "1")
			args := []string{"--no-commit"}
			if tc.forceShared {
				args = append(args, "--force-shared")
			}
			runUpgradeForTest(t, target, args...)
			if _, err := os.Stat(skill); err != nil {
				t.Fatalf("project-docs skill was not installed: %v", err)
			}
			if data, err := os.ReadFile(prompt); err != nil || string(data) == "previous prompt" {
				t.Fatalf("prompt did not receive project-docs guidance: %v", err)
			}
			if tc.hasDocs {
				if data, err := os.ReadFile(index); err != nil || string(data) != "project guide" {
					t.Fatalf("upgrade changed project docs: %q, %v", data, err)
				}
			} else if _, err := os.Stat(docs); !os.IsNotExist(err) {
				t.Fatalf("upgrade created docs: %v", err)
			}
		})
	}
}
