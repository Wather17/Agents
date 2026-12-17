package installer

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wather17/Agents/internal/templates"
)

func TestInstallCreatesFiles(t *testing.T) {
	target := t.TempDir()

	installed, skipped, err := Install(Options{
		TargetPath: target,
		Agent:      templates.Gemini,
		Force:      false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(installed) != 8 {
		t.Fatalf("expected 8 installed files, got %d", len(installed))
	}
	if len(skipped) != 0 {
		t.Fatalf("expected 0 skipped files, got %d", len(skipped))
	}

	if _, err := os.Stat(filepath.Join(target, "GEMINI.md")); err != nil {
		t.Errorf("GEMINI.md was not created: %v", err)
	}

	if _, err := os.Stat(filepath.Join(target, ".agents", "skills", "audit-issues", "SKILL.md")); err != nil {
		t.Errorf(".agents/skills/audit-issues/SKILL.md was not created: %v", err)
	}

	if _, err := os.Stat(filepath.Join(target, ".agents", "skills", "refine-issues", "SKILL.md")); err != nil {
		t.Errorf(".agents/skills/refine-issues/SKILL.md was not created: %v", err)
	}

	if _, err := os.Stat(filepath.Join(target, ".agents", "skills", "autonomous-batch", "SKILL.md")); err != nil {
		t.Errorf(".agents/skills/autonomous-batch/SKILL.md was not created: %v", err)
	}

	info, err := os.Stat(filepath.Join(target, "scripts", "sync-issues.sh"))
	if err != nil {
		t.Errorf("sync-issues.sh was not created: %v", err)
	} else if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("sync-issues.sh should be executable")
	}

	gitignore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
	if err != nil {
		t.Fatalf(".gitignore was not created: %v", err)
	}
	for _, entry := range []string{"/.agent-init-backups/", "/issues/"} {
		if !strings.Contains(string(gitignore), entry) {
			t.Errorf(".gitignore missing expected entry %q: %s", entry, gitignore)
		}
	}
	for _, tracked := range []string{"GEMINI.md", ".agent-init.json", ".agents/skills/audit-issues/SKILL.md", ".agents/skills/refine-issues/SKILL.md", ".agents/skills/autonomous-batch/SKILL.md"} {
		if strings.Contains(string(gitignore), tracked) {
			t.Errorf(".gitignore should not ignore tracked file %q: %s", tracked, gitignore)
		}
	}
}

func TestInstallSkipsIdenticalFiles(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("first install should succeed: %v", err)
	}

	installed, skipped, err := Install(Options{TargetPath: target, Agent: templates.Gemini})
	if err != nil {
		t.Fatalf("second install of identical files should succeed: %v", err)
	}
	if len(installed) != 0 {
		t.Fatalf("expected 0 installed files, got %d", len(installed))
	}
	if len(skipped) != 7 {
		t.Fatalf("expected 7 skipped files, got %d", len(skipped))
	}
}

func TestInstallFailsWhenFilesDifferWithoutForce(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("first install should succeed: %v", err)
	}

	if err := os.WriteFile(filepath.Join(target, "GEMINI.md"), []byte("different content"), 0o644); err != nil {
		t.Fatalf("failed to modify GEMINI.md: %v", err)
	}

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err == nil {
		t.Fatal("install should fail when file differs without force")
	}
}

func TestInstallConflictsLeaveTargetUnchanged(t *testing.T) {
	for _, tc := range []struct {
		conflict string
		addAgent bool
	}{
		{conflict: "AGENTS.md"},
		{conflict: "scripts/sync-issues.sh"},
		{conflict: "scripts/sync-issues.sh", addAgent: true},
	} {
		name := tc.conflict
		if tc.addAgent {
			name = "add agent with " + name
		}
		t.Run(name, func(t *testing.T) {
			target := t.TempDir()
			if tc.addAgent {
				if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
					t.Fatal(err)
				}
			}
			conflict := filepath.Join(target, filepath.FromSlash(tc.conflict))
			if err := os.MkdirAll(filepath.Dir(conflict), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(conflict, []byte("project content"), 0o644); err != nil {
				t.Fatal(err)
			}

			before := targetFiles(t, target)
			installed, _, err := Install(Options{TargetPath: target, Agent: templates.Codex})
			if err == nil || !strings.Contains(err.Error(), conflict) || len(installed) != 0 {
				t.Fatalf("expected conflict before installation at %q, got %v and %v", conflict, installed, err)
			}
			if after := targetFiles(t, target); !maps.Equal(before, after) {
				t.Fatalf("target changed on conflict: before %q, after %q", before, after)
			}
		})
	}
}

func targetFiles(t *testing.T, target string) map[string]string {
	t.Helper()
	files := make(map[string]string)
	if err := filepath.WalkDir(target, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			files[path] = "/"
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files[path] = string(data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

func TestInstallSucceedsWithForce(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("first install should succeed: %v", err)
	}

	if err := os.WriteFile(filepath.Join(target, "GEMINI.md"), []byte("different content"), 0o644); err != nil {
		t.Fatalf("failed to modify GEMINI.md: %v", err)
	}

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini, Force: true}); err != nil {
		t.Fatalf("install with force should succeed: %v", err)
	}
}

func TestInstallDoesNotDuplicateGitignoreEntries(t *testing.T) {
	target := t.TempDir()

	if err := os.WriteFile(filepath.Join(target, ".gitignore"), []byte("# Regra local\n/custom.tmp\n/.agent-init-backups/\n/issues/\n"), 0o644); err != nil {
		t.Fatalf("failed to create .gitignore: %v", err)
	}

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("install should succeed: %v", err)
	}

	gitignore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
	if err != nil {
		t.Fatalf("failed to read .gitignore: %v", err)
	}

	want := "# Regra local\n/custom.tmp\n/.agent-init-backups/\n/issues/\n"
	if string(gitignore) != want {
		t.Fatalf("gitignore changed unexpectedly: got %q, want %q", string(gitignore), want)
	}
}

func TestContainsLineHandlesCRLF(t *testing.T) {
	existing := "GEMINI.md\r\nissues/\r\n"

	if !containsLine(existing, "GEMINI.md") {
		t.Error("expected GEMINI.md to be found in CRLF text")
	}
	if !containsLine(existing, "issues/") {
		t.Error("expected issues/ to be found in CRLF text")
	}
}

func TestEnsureGitignorePreservesCRLFAndRemovesLegacyEntries(t *testing.T) {
	target := t.TempDir()
	gitignorePath := filepath.Join(target, ".gitignore")
	initial := strings.Join([]string{
		"# Custom rule",
		"/local.tmp",
		"# AI agent configuration files",
		"/.agent-init.json",
		"GEMINI.md",
		"/.agents/skills/audit-issues/SKILL.md",
		"issues/",
		"",
	}, "\r\n")
	if err := os.WriteFile(gitignorePath, []byte(initial), 0o644); err != nil {
		t.Fatalf("failed to create CRLF .gitignore: %v", err)
	}

	if err := ensureGitignore(target, templates.Gemini); err != nil {
		t.Fatalf("ensureGitignore should support CRLF files: %v", err)
	}

	content, err := os.ReadFile(gitignorePath)
	if err != nil {
		t.Fatalf("failed to read .gitignore: %v", err)
	}
	text := string(content)
	for _, want := range []string{"# Custom rule\r\n", "/local.tmp\r\n", "issues/\r\n", "/.agent-init-backups/\r\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("expected %q in CRLF .gitignore: %q", want, text)
		}
	}
	for _, removed := range []string{"GEMINI.md", ".agent-init.json", ".agents/skills/audit-issues/SKILL.md", "# AI agent configuration files", "# Synced GitHub issues"} {
		if strings.Contains(text, removed) {
			t.Errorf("expected legacy entry %q to be removed: %q", removed, text)
		}
	}
}

func TestInstallCreatesOpenCodeFiles(t *testing.T) {
	target := t.TempDir()

	installed, skipped, err := Install(Options{
		TargetPath: target,
		Agent:      templates.OpenCode,
		Force:      false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(installed) != 8 {
		t.Fatalf("expected 8 installed files, got %d", len(installed))
	}
	if len(skipped) != 0 {
		t.Fatalf("expected 0 skipped files, got %d", len(skipped))
	}

	if _, err := os.Stat(filepath.Join(target, "AGENTS.md")); err != nil {
		t.Errorf("AGENTS.md was not created: %v", err)
	}

	if _, err := os.Stat(filepath.Join(target, ".opencode", "skill", "audit-issues", "SKILL.md")); err != nil {
		t.Errorf(".opencode/skill/audit-issues/SKILL.md was not created: %v", err)
	}

	if _, err := os.Stat(filepath.Join(target, ".opencode", "skill", "refine-issues", "SKILL.md")); err != nil {
		t.Errorf(".opencode/skill/refine-issues/SKILL.md was not created: %v", err)
	}

	if _, err := os.Stat(filepath.Join(target, ".opencode", "skill", "autonomous-batch", "SKILL.md")); err != nil {
		t.Errorf(".opencode/skill/autonomous-batch/SKILL.md was not created: %v", err)
	}

	gitignore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
	if err != nil {
		t.Fatalf(".gitignore was not created: %v", err)
	}
	for _, entry := range []string{"/.agent-init-backups/", "/issues/"} {
		if !strings.Contains(string(gitignore), entry) {
			t.Errorf(".gitignore missing expected entry %q: %s", entry, gitignore)
		}
	}
	for _, tracked := range []string{"AGENTS.md", ".agent-init.json", ".opencode/skill/audit-issues/SKILL.md", ".opencode/skill/refine-issues/SKILL.md", ".opencode/skill/autonomous-batch/SKILL.md"} {
		if strings.Contains(string(gitignore), tracked) {
			t.Errorf(".gitignore should not ignore tracked file %q: %s", tracked, gitignore)
		}
	}
}

func TestInstallCreatesCodexAndClaudeFiles(t *testing.T) {
	tests := []struct {
		name        string
		agent       templates.Agent
		prompt      string
		skillTarget string
	}{
		{name: "codex", agent: templates.Codex, prompt: "AGENTS.md", skillTarget: ".agents/skills/audit-issues/SKILL.md"},
		{name: "claude", agent: templates.Claude, prompt: "CLAUDE.md", skillTarget: ".claude/skills/audit-issues/SKILL.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := t.TempDir()
			installed, skipped, err := Install(Options{TargetPath: target, Agent: tt.agent})
			if err != nil {
				t.Fatal(err)
			}
			if len(installed) != 8 || len(skipped) != 0 {
				t.Fatalf("unexpected results: installed=%d skipped=%d", len(installed), len(skipped))
			}
			for _, path := range []string{tt.prompt, tt.skillTarget, manifestFilename} {
				if _, err := os.Stat(filepath.Join(target, path)); err != nil {
					t.Errorf("expected %s: %v", path, err)
				}
			}
		})
	}
}

func TestInstallCodexAndOpenCodeSharePrompt(t *testing.T) {
	target := t.TempDir()
	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Codex}); err != nil {
		t.Fatal(err)
	}
	installed, skipped, err := Install(Options{TargetPath: target, Agent: templates.OpenCode})
	if err != nil {
		t.Fatal(err)
	}
	if len(installed) != 5 || len(skipped) != 2 {
		t.Fatalf("expected only opencode skills installed: installed=%d skipped=%d", len(installed), len(skipped))
	}
	for _, result := range skipped {
		if result.Path != filepath.Join(target, "AGENTS.md") && result.Path != filepath.Join(target, "scripts/sync-issues.sh") {
			t.Errorf("unexpected skipped file: %s", result.Path)
		}
	}
}

func TestUpgradeRestoresRegisteredAgentSkills(t *testing.T) {
	tests := []struct {
		name  string
		agent templates.Agent
		path  string
	}{
		{name: "codex", agent: templates.Codex, path: ".agents/skills/audit-issues/SKILL.md"},
		{name: "opencode", agent: templates.OpenCode, path: ".opencode/skill/audit-issues/SKILL.md"},
		{name: "claude", agent: templates.Claude, path: ".claude/skills/audit-issues/SKILL.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := t.TempDir()
			if _, _, err := Install(Options{TargetPath: target, Agent: tt.agent}); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(target, tt.path)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if _, _, err := Upgrade(target); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("skill was not restored: %v", err)
			}
		})
	}
}

func TestInstallMultipleAgents(t *testing.T) {
	target := t.TempDir()

	installed, skipped, err := Install(Options{TargetPath: target, Agent: templates.Gemini})
	if err != nil {
		t.Fatalf("gemini install should succeed: %v", err)
	}
	if len(installed) != 8 || len(skipped) != 0 {
		t.Fatalf("unexpected gemini install result: installed=%d skipped=%d", len(installed), len(skipped))
	}

	installed, skipped, err = Install(Options{TargetPath: target, Agent: templates.OpenCode})
	if err != nil {
		t.Fatalf("opencode install after gemini should succeed: %v", err)
	}

	if len(installed) != 6 {
		t.Fatalf("expected 6 installed files for opencode, got %d", len(installed))
	}
	if installed[0].Path != filepath.Join(target, "AGENTS.md") {
		t.Errorf("expected AGENTS.md to be installed, got %s", installed[0].Path)
	}

	if len(skipped) != 1 {
		t.Fatalf("expected 1 skipped file for opencode, got %d", len(skipped))
	}
	foundSync := false
	for _, s := range skipped {
		if s.Path == filepath.Join(target, "scripts", "sync-issues.sh") {
			foundSync = true
		}
	}
	if !foundSync {
		t.Error("expected scripts/sync-issues.sh to be skipped")
	}

	gitignore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
	if err != nil {
		t.Fatalf("failed to read .gitignore: %v", err)
	}
	for _, entry := range []string{"/.agent-init-backups/", "/issues/"} {
		if !strings.Contains(string(gitignore), entry) {
			t.Errorf(".gitignore missing expected entry %q: %s", entry, gitignore)
		}
	}
	for _, tracked := range []string{
		"GEMINI.md",
		"AGENTS.md",
		".agent-init.json",
		".agents/skills/audit-issues/SKILL.md",
		".opencode/skill/audit-issues/SKILL.md",
	} {
		if strings.Contains(string(gitignore), tracked) {
			t.Errorf(".gitignore should not ignore tracked file %q: %s", tracked, gitignore)
		}
	}
}

func TestUpgradeUpdatesExistingPrompts(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("install should succeed: %v", err)
	}

	if err := os.WriteFile(filepath.Join(target, "GEMINI.md"), []byte("modified"), 0o644); err != nil {
		t.Fatalf("failed to modify GEMINI.md: %v", err)
	}

	installed, skipped, err := Upgrade(target)
	if err != nil {
		t.Fatalf("upgrade should succeed: %v", err)
	}

	if len(installed) != 1 {
		t.Fatalf("expected 1 updated file, got %d", len(installed))
	}
	if installed[0].Path != filepath.Join(target, "GEMINI.md") {
		t.Errorf("expected GEMINI.md to be updated, got %s", installed[0].Path)
	}
	if len(skipped) != 5 {
		t.Fatalf("expected 5 skipped files, got %d", len(skipped))
	}

	content, err := os.ReadFile(filepath.Join(target, "GEMINI.md"))
	if err != nil {
		t.Fatalf("failed to read GEMINI.md: %v", err)
	}
	if strings.Contains(string(content), "modified") {
		t.Errorf("GEMINI.md was not updated to template content")
	}
}

func TestUpgradeUpdatesSkillAndAgent(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("install should succeed: %v", err)
	}

	for _, path := range []string{
		filepath.Join(target, ".agents", "skills", "audit-issues", "SKILL.md"),
		filepath.Join(target, ".agents", "skills", "refine-issues", "SKILL.md"),
		filepath.Join(target, ".agents", "skills", "autonomous-batch", "SKILL.md"),
	} {
		if err := os.WriteFile(path, []byte("modified"), 0o644); err != nil {
			t.Fatalf("failed to modify %s: %v", path, err)
		}
	}

	installed, skipped, err := Upgrade(target)
	if err != nil {
		t.Fatalf("upgrade should succeed: %v", err)
	}

	if len(installed) != 3 {
		t.Fatalf("expected 3 updated files, got %d", len(installed))
	}
	for _, r := range installed {
		if r.Ignored != false {
			t.Errorf("updated file %s should be tracked (Ignored=false)", r.Path)
		}
		content, err := os.ReadFile(r.Path)
		if err != nil {
			t.Fatalf("failed to read %s: %v", r.Path, err)
		}
		if strings.Contains(string(content), "modified") {
			t.Errorf("%s was not updated to template content", r.Path)
		}
	}
	if len(skipped) != 3 {
		t.Fatalf("expected 3 skipped files (GEMINI.md, project-docs, and swarm-autonomous-batch), got %d", len(skipped))
	}
}

func TestUpgradeInstallsMissingAuxiliaryFilesForExistingAgents(t *testing.T) {
	tests := []struct {
		name           string
		promptSource   string
		promptTarget   string
		missingTarget  string
		auxiliaryPaths []string
		ignoredEntries []string
	}{
		{
			name:           "gemini",
			promptSource:   "AGENTS.md",
			promptTarget:   "GEMINI.md",
			missingTarget:  "AGENTS.md",
			auxiliaryPaths: []string{".agents/skills/audit-issues/SKILL.md", ".agents/skills/refine-issues/SKILL.md", ".agents/skills/autonomous-batch/SKILL.md"},
			ignoredEntries: []string{"/.agent-init-backups/", "/issues/"},
		},
		{
			name:           "opencode",
			promptSource:   "AGENTS.md",
			promptTarget:   "AGENTS.md",
			missingTarget:  "GEMINI.md",
			auxiliaryPaths: []string{".opencode/skill/audit-issues/SKILL.md", ".opencode/skill/refine-issues/SKILL.md", ".opencode/skill/autonomous-batch/SKILL.md"},
			ignoredEntries: []string{"/.agent-init-backups/", "/issues/"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := t.TempDir()
			content, err := templates.Read(tt.promptSource)
			if err != nil {
				t.Fatalf("failed to read prompt template: %v", err)
			}
			if err := os.WriteFile(filepath.Join(target, tt.promptTarget), content, 0o644); err != nil {
				t.Fatalf("failed to create existing prompt: %v", err)
			}

			installed, skipped, err := Upgrade(target)
			if err != nil {
				t.Fatalf("upgrade should succeed: %v", err)
			}
			if len(installed) != 5 {
				t.Fatalf("expected 5 auxiliary files to be installed, got %d", len(installed))
			}
			if len(skipped) != 1 {
				t.Fatalf("expected the existing prompt to be skipped, got %d skipped files", len(skipped))
			}

			for _, relativePath := range tt.auxiliaryPaths {
				path := filepath.Join(target, relativePath)
				if _, err := os.Stat(path); err != nil {
					t.Errorf("expected auxiliary file %s to be installed: %v", path, err)
				}
			}
			if _, err := os.Stat(filepath.Join(target, tt.missingTarget)); err == nil {
				t.Errorf("upgrade should not install the new agent prompt %s", tt.missingTarget)
			}

			gitignore, err := os.ReadFile(filepath.Join(target, ".gitignore"))
			if err != nil {
				t.Fatalf("upgrade should create .gitignore: %v", err)
			}
			for _, entry := range tt.ignoredEntries {
				if !strings.Contains(string(gitignore), entry) {
					t.Errorf(".gitignore missing expected entry %q: %s", entry, gitignore)
				}
			}
		})
	}
}

func TestUpgradeDoesNotInstallFilesWithoutAnAgentPrompt(t *testing.T) {
	target := t.TempDir()

	installed, skipped, err := Upgrade(target)
	if err != nil {
		t.Fatalf("upgrade should succeed: %v", err)
	}
	if len(installed) != 0 || len(skipped) != 0 {
		t.Fatalf("upgrade without an installed agent should do nothing: installed=%d skipped=%d", len(installed), len(skipped))
	}

	for _, relativePath := range []string{
		".agents/skills/audit-issues/SKILL.md",
		".agents/skills/refine-issues/SKILL.md",
		".agents/skills/autonomous-batch/SKILL.md",
		".opencode/skill/audit-issues/SKILL.md",
		".opencode/skill/refine-issues/SKILL.md",
		".opencode/skill/autonomous-batch/SKILL.md",
	} {
		path := filepath.Join(target, relativePath)
		if _, err := os.Stat(path); err == nil {
			t.Errorf("upgrade should not install auxiliary file %s without an agent prompt", path)
		}
	}
}

func TestUpgradeRemovesLegacyFlatSkillFiles(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("install should succeed: %v", err)
	}

	legacyPaths := []string{
		filepath.Join(target, ".agents", "skills", "refine-issues.md"),
		filepath.Join(target, ".agents", "skills", "autonomous-batch.md"),
		filepath.Join(target, "agents", "issue-architect.md"),
		filepath.Join(target, ".opencode", "agent", "issue-architect.md"),
	}
	for _, path := range legacyPaths {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("failed to create directory for %s: %v", path, err)
		}
		if err := os.WriteFile(path, []byte("legacy content"), 0o644); err != nil {
			t.Fatalf("failed to create legacy skill %s: %v", path, err)
		}
	}

	if _, _, err := Upgrade(target); err != nil {
		t.Fatalf("upgrade should succeed: %v", err)
	}

	for _, path := range legacyPaths {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("legacy skill file %s should have been removed", path)
		}
	}
	for _, relativePath := range []string{"agents", filepath.Join(".opencode", "agent")} {
		if _, err := os.Stat(filepath.Join(target, relativePath)); err == nil {
			t.Errorf("empty legacy directory %s should have been removed", relativePath)
		}
	}
	for _, relativePath := range []string{
		filepath.Join(".agents", "skills", "refine-issues", "SKILL.md"),
		filepath.Join(".agents", "skills", "autonomous-batch", "SKILL.md"),
	} {
		if _, err := os.Stat(filepath.Join(target, relativePath)); err != nil {
			t.Errorf("expected %s to be installed: %v", relativePath, err)
		}
	}
}

func TestUpgradeDoesNotInstallNewAgents(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("install should succeed: %v", err)
	}

	installed, skipped, err := Upgrade(target)
	if err != nil {
		t.Fatalf("upgrade should succeed: %v", err)
	}

	if len(installed) != 0 {
		t.Fatalf("expected 0 updated files, got %d", len(installed))
	}
	if len(skipped) != 6 {
		t.Fatalf("expected 6 skipped files, got %d", len(skipped))
	}

	if _, err := os.Stat(filepath.Join(target, "AGENTS.md")); err == nil {
		t.Error("AGENTS.md should not be created by upgrade")
	}
}

func TestUpgradeDoesNotTouchSharedScripts(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("install should succeed: %v", err)
	}

	if err := os.WriteFile(filepath.Join(target, "scripts", "sync-issues.sh"), []byte("#!/bin/bash\necho custom"), 0o755); err != nil {
		t.Fatalf("failed to modify sync-issues.sh: %v", err)
	}

	installed, skipped, err := Upgrade(target)
	if err != nil {
		t.Fatalf("upgrade should succeed: %v", err)
	}

	if len(installed) != 0 {
		t.Fatalf("expected 0 updated files, got %d", len(installed))
	}
	if len(skipped) != 6 {
		t.Fatalf("expected 6 skipped files, got %d", len(skipped))
	}

	content, err := os.ReadFile(filepath.Join(target, "scripts", "sync-issues.sh"))
	if err != nil {
		t.Fatalf("failed to read sync-issues.sh: %v", err)
	}
	if !strings.Contains(string(content), "custom") {
		t.Error("sync-issues.sh should not be modified by upgrade")
	}
}

func TestUpgradeWithOptionsUpdatesSharedScriptOnceForMultipleAgents(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("gemini install should succeed: %v", err)
	}
	if _, _, err := Install(Options{TargetPath: target, Agent: templates.OpenCode}); err != nil {
		t.Fatalf("opencode install should succeed: %v", err)
	}

	syncPath := filepath.Join(target, sharedSyncIssuesPath)
	if err := os.WriteFile(syncPath, []byte("custom sync script"), 0o755); err != nil {
		t.Fatalf("failed to customize sync-issues.sh: %v", err)
	}

	installed, skipped, err := UpgradeWithOptions(target, UpgradeOptions{IncludeShared: true})
	if err != nil {
		t.Fatalf("upgrade with shared files should succeed: %v", err)
	}
	if len(installed) != 1 {
		t.Fatalf("expected one updated shared file, got %d", len(installed))
	}
	if installed[0].Path != syncPath {
		t.Fatalf("expected %s to be updated, got %s", syncPath, installed[0].Path)
	}
	if len(skipped) != 12 {
		t.Fatalf("expected twelve identical agent files to be skipped, got %d", len(skipped))
	}

	expected, err := templates.Read("scripts/sync-issues.sh")
	if err != nil {
		t.Fatalf("failed to read sync-issues.sh template: %v", err)
	}
	actual, err := os.ReadFile(syncPath)
	if err != nil {
		t.Fatalf("failed to read updated sync-issues.sh: %v", err)
	}
	if string(actual) != string(expected) {
		t.Error("shared sync-issues.sh was not updated to the template")
	}
	info, err := os.Stat(syncPath)
	if err != nil {
		t.Fatalf("failed to stat sync-issues.sh: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Error("updated sync-issues.sh should be executable")
	}
}

func TestUpgradeWithOptionsCreatesMissingSharedScript(t *testing.T) {
	target := t.TempDir()

	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Gemini}); err != nil {
		t.Fatalf("install should succeed: %v", err)
	}
	if err := os.Remove(filepath.Join(target, sharedSyncIssuesPath)); err != nil {
		t.Fatalf("failed to remove sync-issues.sh: %v", err)
	}

	installed, skipped, err := UpgradeWithOptions(target, UpgradeOptions{IncludeShared: true})
	if err != nil {
		t.Fatalf("upgrade with shared files should succeed: %v", err)
	}
	if len(installed) != 1 || installed[0].Path != filepath.Join(target, sharedSyncIssuesPath) {
		t.Fatalf("expected only the missing shared script to be installed, got %+v", installed)
	}
	if len(skipped) != 6 {
		t.Fatalf("expected six identical agent files to be skipped, got %d", len(skipped))
	}
}

func TestUpgradeWithOptionsDoesNothingWithoutAnAgent(t *testing.T) {
	target := t.TempDir()

	installed, skipped, err := UpgradeWithOptions(target, UpgradeOptions{IncludeShared: true})
	if err != nil {
		t.Fatalf("upgrade without an agent should succeed: %v", err)
	}
	if len(installed) != 0 || len(skipped) != 0 {
		t.Fatalf("upgrade without an agent should do nothing: installed=%d skipped=%d", len(installed), len(skipped))
	}
	if _, err := os.Stat(filepath.Join(target, sharedSyncIssuesPath)); err == nil {
		t.Error("upgrade without an agent should not create sync-issues.sh")
	}
}

func TestUpgradeWithOptionsSupportsLegacyPrompt(t *testing.T) {
	target := t.TempDir()
	prompt, err := templates.Read("AGENTS.md")
	if err != nil {
		t.Fatalf("failed to read prompt template: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "GEMINI.md"), prompt, 0o644); err != nil {
		t.Fatalf("failed to create legacy prompt: %v", err)
	}

	installed, _, err := UpgradeWithOptions(target, UpgradeOptions{IncludeShared: true})
	if err != nil {
		t.Fatalf("upgrade of legacy prompt should succeed: %v", err)
	}
	if len(installed) != 6 {
		t.Fatalf("expected five skills and the shared script, got %d files", len(installed))
	}
	if _, err := os.Stat(filepath.Join(target, sharedSyncIssuesPath)); err != nil {
		t.Fatalf("shared sync-issues.sh was not created: %v", err)
	}
}

func TestUpgradeMigratesLegacyGitignoreEntriesPreservingCustomAndBackups(t *testing.T) {
	target := t.TempDir()
	prompt, err := templates.Read("AGENTS.md")
	if err != nil {
		t.Fatalf("failed to read prompt template: %v", err)
	}
	if err := os.WriteFile(filepath.Join(target, "AGENTS.md"), prompt, 0o644); err != nil {
		t.Fatalf("failed to create AGENTS.md: %v", err)
	}
	if err := writeManifest(target, manifest{Version: manifestVersion, Agents: []templates.Agent{templates.Codex}}); err != nil {
		t.Fatalf("failed to write manifest: %v", err)
	}

	legacyGitignore := strings.Join([]string{
		"/dist/",
		"",
		"# AI agent configuration files",
		"/.agent-init.json",
		"/.agent-init-backups/",
		"/AGENTS.md",
		"/.agents/skills/audit-issues/SKILL.md",
		"/.agents/skills/refine-issues/SKILL.md",
		"/.agents/skills/autonomous-batch/SKILL.md",
		"/.agents/skills/project-docs/SKILL.md",
		"",
		"# Synced GitHub issues",
		"/issues/",
		"",
	}, "\n")
	gitignorePath := filepath.Join(target, ".gitignore")
	if err := os.WriteFile(gitignorePath, []byte(legacyGitignore), 0o644); err != nil {
		t.Fatalf("failed to write legacy .gitignore: %v", err)
	}

	if _, _, err := Upgrade(target); err != nil {
		t.Fatalf("upgrade should migrate legacy .gitignore: %v", err)
	}

	updated, err := os.ReadFile(gitignorePath)
	if err != nil {
		t.Fatalf("failed to read migrated .gitignore: %v", err)
	}
	text := string(updated)
	for _, keep := range []string{"/dist/\n", "/.agent-init-backups/\n", "# Synced GitHub issues\n", "/issues/\n"} {
		if !strings.Contains(text, keep) {
			t.Errorf("migrated .gitignore missing %q: %q", keep, text)
		}
	}
	for _, remove := range []string{"# AI agent configuration files", ".agent-init.json", "AGENTS.md", ".agents/skills/"} {
		if strings.Contains(text, remove) {
			t.Errorf("migrated .gitignore should not contain %q: %q", remove, text)
		}
	}
}

func TestUpgradeAutoUpdatesUnmodifiedSharedScriptUsingTemplateHash(t *testing.T) {
	target := t.TempDir()
	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Codex}); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	previousScript := []byte("#!/usr/bin/env bash\necho old template\n")
	syncPath := filepath.Join(target, sharedSyncIssuesPath)
	if err := os.WriteFile(syncPath, previousScript, 0o755); err != nil {
		t.Fatal(err)
	}
	state, _, err := readManifest(target)
	if err != nil {
		t.Fatal(err)
	}
	setTemplateHash(&state, sharedSyncIssuesPath, sha256Digest(previousScript))
	if err := writeManifest(target, state); err != nil {
		t.Fatal(err)
	}

	installed, _, err := Upgrade(target)
	if err != nil {
		t.Fatalf("upgrade should auto-update unmodified shared script: %v", err)
	}
	if len(installed) != 1 || installed[0].Path != syncPath {
		t.Fatalf("expected %s to be auto-updated, got %+v", syncPath, installed)
	}

	expected, err := templates.Read(sharedSyncIssuesPath)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(syncPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(actual) != string(expected) {
		t.Fatalf("expected auto-updated sync-issues.sh to match embedded template")
	}

	updatedState, _, err := readManifest(target)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := updatedState.TemplateHashes[sharedSyncIssuesPath], sha256Digest(expected); got != want {
		t.Fatalf("updated templateHashes = %q, want %q", got, want)
	}
}

func TestUpgradeDryRunDoesNotModifyFiles(t *testing.T) {
	target := t.TempDir()
	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Codex}); err != nil {
		t.Fatal(err)
	}

	skillPath := filepath.Join(target, ".agents", "skills", "audit-issues", "SKILL.md")
	if err := os.WriteFile(skillPath, []byte("outdated skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(target, ".agents", "skills", "refine-issues.md")
	if err := os.WriteFile(legacyPath, []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}

	installed, skipped, err := UpgradeWithOptions(target, UpgradeOptions{DryRun: true})
	if err != nil {
		t.Fatalf("dry-run upgrade failed: %v", err)
	}
	if len(installed) != 1 || installed[0].Path != skillPath {
		t.Fatalf("expected 1 would-update file (%s), got %+v", skillPath, installed)
	}
	if len(skipped) != 5 {
		t.Fatalf("expected 5 skipped files, got %d", len(skipped))
	}

	data, err := os.ReadFile(skillPath)
	if err != nil || string(data) != "outdated skill" {
		t.Fatalf("dry-run modified skill on disk: %q, %v", data, err)
	}
	if _, err := os.Stat(legacyPath); err != nil {
		t.Fatalf("dry-run removed legacy skill file: %v", err)
	}
}
