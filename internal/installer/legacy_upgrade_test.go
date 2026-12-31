package installer

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/Wather17/Agents/internal/templates"
)

func TestUpgradeDoesNotAdoptAuthoredPrompts(t *testing.T) {
	for _, prompt := range []string{"AGENTS.md", "GEMINI.md"} {
		t.Run(prompt, func(t *testing.T) {
			target := t.TempDir()
			writeUpgradeFixture(t, target, prompt, []byte("# Instruções próprias\n\nPreservar.\n"))
			writeUpgradeFixture(t, target, ".agents/skills/refine-issues.md", []byte("own skill"))
			before := targetFiles(t, target)

			installed, skipped, err := Upgrade(target)
			if err != nil || len(installed) != 0 || len(skipped) != 0 {
				t.Fatalf("unexpected upgrade result: %v, %v, %v", installed, skipped, err)
			}
			if !maps.Equal(before, targetFiles(t, target)) {
				t.Fatal("upgrade changed a target with only an authored prompt")
			}
		})
	}
}

func TestUpgradeRecognizesHistoricalPromptsBesideAuthoredPrompts(t *testing.T) {
	for _, tc := range []struct {
		prompt   string
		authored string
		agent    templates.Agent
		skill    string
	}{
		{"GEMINI.md", "AGENTS.md", templates.Antigravity, ".agents/skills/audit-issues/SKILL.md"},
		{"AGENTS.md", "GEMINI.md", templates.OpenCode, ".opencode/skill/audit-issues/SKILL.md"},
	} {
		t.Run(tc.prompt, func(t *testing.T) {
			target := t.TempDir()
			writeUpgradeFixture(t, target, tc.prompt, readLegacyFixture(t, tc.prompt))
			authored := []byte("# Autoral\r\n\r\nManter estes bytes.\r\n")
			writeUpgradeFixture(t, target, tc.authored, authored)

			if _, _, err := Upgrade(target); err != nil {
				t.Fatal(err)
			}
			value, exists, err := readManifest(target)
			if err != nil || !exists || len(value.Agents) != 1 || value.Agents[0] != tc.agent {
				t.Fatalf("unexpected manifest: %+v, %t, %v", value, exists, err)
			}
			want, err := templates.Read("AGENTS.md")
			if err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(filepath.Join(target, tc.prompt)); err != nil || !bytes.Equal(data, want) {
				t.Fatalf("historical prompt was not updated: %v", err)
			}
			if data, err := os.ReadFile(filepath.Join(target, tc.authored)); err != nil || !bytes.Equal(data, authored) {
				t.Fatalf("authored prompt was changed: %v", err)
			}
			if _, err := os.Stat(filepath.Join(target, tc.skill)); err != nil {
				t.Fatalf("expected native skill: %v", err)
			}
		})
	}
}

func writeUpgradeFixture(t *testing.T, target, relativePath string, data []byte) {
	t.Helper()
	path := filepath.Join(target, relativePath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readLegacyFixture(t *testing.T, prompt string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "legacy-v0.3.0-"+prompt))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestUpgradeRecognizesManagedPromptWithMemoryTokenAndCustomNotes(t *testing.T) {
	target := t.TempDir()
	prompt, err := templates.Read("AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	custom := bytes.Replace(
		prompt,
		[]byte(memoryStart+"\n"+memoryEnd),
		[]byte(memoryStart+"\n- Projeto usa PostgreSQL 16 na porta 5433.\n"+memoryEnd),
		1,
	)
	writeUpgradeFixture(t, target, "CLAUDE.md", custom)

	if _, _, err := Upgrade(target); err != nil {
		t.Fatalf("upgrade failed: %v", err)
	}
	state, exists, err := readManifest(target)
	if err != nil || !exists || len(state.Agents) != 1 || state.Agents[0] != templates.Claude {
		t.Fatalf("expected claude manifest inferred from memory token, got %+v, exists=%v, err=%v", state, exists, err)
	}
	updated, err := os.ReadFile(filepath.Join(target, "CLAUDE.md"))
	if err != nil || !bytes.Contains(updated, []byte("PostgreSQL 16 na porta 5433")) {
		t.Fatalf("expected custom project memory preserved, got %q, %v", updated, err)
	}
}

func TestUpgradeRecordsSharedHashWhenIdenticalWithoutForceShared(t *testing.T) {
	target := t.TempDir()
	prompt, err := templates.Read("AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	syncScript, err := templates.Read("scripts/sync-issues.sh")
	if err != nil {
		t.Fatal(err)
	}

	// Simulate v1 manifest (no templateHashes) with identical sync-issues.sh.
	writeUpgradeFixture(t, target, ".agent-init.json", []byte("{\n  \"version\": 1,\n  \"agents\": [\"codex\"]\n}\n"))
	writeUpgradeFixture(t, target, "AGENTS.md", prompt)
	writeUpgradeFixture(t, target, "scripts/sync-issues.sh", syncScript)

	// --dry-run must not rewrite .agent-init.json.
	if _, _, err := UpgradeWithOptions(target, UpgradeOptions{DryRun: true}); err != nil {
		t.Fatalf("dry-run upgrade failed: %v", err)
	}
	beforeDryRun, err := os.ReadFile(filepath.Join(target, ".agent-init.json"))
	if err != nil || bytes.Contains(beforeDryRun, []byte("templateHashes")) {
		t.Fatalf("dry-run modified manifest unexpectedly: %q, %v", beforeDryRun, err)
	}

	if _, _, err := Upgrade(target); err != nil {
		t.Fatalf("upgrade failed: %v", err)
	}
	state, exists, err := readManifest(target)
	if err != nil || !exists {
		t.Fatalf("expected manifest v2 after upgrade, exists=%v err=%v", exists, err)
	}
	wantHash := sha256Digest(syncScript)
	if got := state.TemplateHashes["scripts/sync-issues.sh"]; got != wantHash {
		t.Fatalf("expected templateHashes[scripts/sync-issues.sh]=%q, got %q", wantHash, got)
	}

	// Divergent shared script without prior hash must stay untouched and unhashed.
	customTarget := t.TempDir()
	writeUpgradeFixture(t, customTarget, ".agent-init.json", []byte("{\n  \"version\": 1,\n  \"agents\": [\"codex\"]\n}\n"))
	writeUpgradeFixture(t, customTarget, "AGENTS.md", prompt)
	writeUpgradeFixture(t, customTarget, "scripts/sync-issues.sh", []byte("#!/usr/bin/env bash\necho custom\n"))

	if _, _, err := Upgrade(customTarget); err != nil {
		t.Fatalf("upgrade on custom script failed: %v", err)
	}
	customState, _, err := readManifest(customTarget)
	if err != nil {
		t.Fatal(err)
	}
	if got := customState.TemplateHashes["scripts/sync-issues.sh"]; got != "" {
		t.Fatalf("expected no recorded hash for divergent unhashed script, got %q", got)
	}
	gotScript, err := os.ReadFile(filepath.Join(customTarget, "scripts/sync-issues.sh"))
	if err != nil || string(gotScript) != "#!/usr/bin/env bash\necho custom\n" {
		t.Fatalf("custom script was unexpectedly modified: %q, %v", gotScript, err)
	}
}
