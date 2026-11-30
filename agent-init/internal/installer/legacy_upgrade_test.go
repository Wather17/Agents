package installer

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/Wather17/Agents/agent-init/internal/templates"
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
			want, err := templates.Read("files/" + tc.prompt)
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
