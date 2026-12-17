package installer

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Wather17/Agents/internal/templates"
)

func TestManifestTracksCanonicalAgentsInOrder(t *testing.T) {
	target := t.TempDir()
	for _, agent := range []templates.Agent{templates.OpenCode, templates.Antigravity, templates.Claude, templates.Codex} {
		if _, _, err := Install(Options{TargetPath: target, Agent: agent}); err != nil {
			t.Fatalf("installing %s: %v", agent, err)
		}
	}

	state, exists, err := readManifest(target)
	if err != nil || !exists {
		t.Fatalf("reading manifest: exists=%v err=%v", exists, err)
	}
	want := []templates.Agent{templates.Antigravity, templates.Claude, templates.Codex, templates.OpenCode}
	if !reflect.DeepEqual(state.Agents, want) {
		t.Fatalf("manifest agents = %v, want %v", state.Agents, want)
	}

	data, err := os.ReadFile(filepath.Join(target, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), manifestFilename) {
		t.Fatalf("manifest %s should not be ignored in .gitignore: %s", manifestFilename, data)
	}
	if !strings.Contains(string(data), "/issues/") || !strings.Contains(string(data), "/.agent-init-backups/") {
		t.Fatalf("expected backups and issues in .gitignore: %s", data)
	}
}

func TestInstallRejectsInvalidManifestBeforeWritingTemplates(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, manifestFilename), []byte("not-json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Codex}); err == nil {
		t.Fatal("expected invalid manifest to fail")
	}
	if _, err := os.Stat(filepath.Join(target, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("AGENTS.md should not be written, got err=%v", err)
	}
}

func TestUpgradeMigratesLegacyPrompts(t *testing.T) {
	target := t.TempDir()
	for _, name := range []string{"GEMINI.md", "AGENTS.md"} {
		legacy := bytes.ReplaceAll(readLegacyFixture(t, name), []byte("\n"), []byte("\r\n"))
		writeUpgradeFixture(t, target, name, legacy)
	}
	if _, _, err := Upgrade(target); err != nil {
		t.Fatal(err)
	}
	state, exists, err := readManifest(target)
	if err != nil || !exists {
		t.Fatalf("reading migrated manifest: exists=%v err=%v", exists, err)
	}
	want := []templates.Agent{templates.Antigravity, templates.OpenCode}
	if !reflect.DeepEqual(state.Agents, want) {
		t.Fatalf("migrated agents = %v, want %v", state.Agents, want)
	}
	if _, err := os.Stat(filepath.Join(target, ".opencode/skill/audit-issues/SKILL.md")); err != nil {
		t.Fatalf("legacy AGENTS.md should migrate as opencode: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, ".claude/skills/audit-issues/SKILL.md")); !os.IsNotExist(err) {
		t.Fatalf("upgrade should not infer claude, got err=%v", err)
	}
}

func TestInstallWritesManifestV2WithFrameworkAndTemplateHashes(t *testing.T) {
	target := t.TempDir()
	if _, _, err := Install(Options{TargetPath: target, Agent: templates.Codex}); err != nil {
		t.Fatalf("install failed: %v", err)
	}

	state, exists, err := readManifest(target)
	if err != nil || !exists {
		t.Fatalf("reading manifest: exists=%v err=%v", exists, err)
	}
	if state.Version != manifestVersion {
		t.Fatalf("manifest version = %d, want %d", state.Version, manifestVersion)
	}
	if state.Framework != manifestFramework {
		t.Fatalf("manifest framework = %q, want %q", state.Framework, manifestFramework)
	}
	syncBytes, err := templates.Read("scripts/sync-issues.sh")
	if err != nil {
		t.Fatalf("reading embedded sync-issues.sh: %v", err)
	}
	if got, want := state.TemplateHashes[sharedSyncIssuesPath], sha256Digest(syncBytes); got != want {
		t.Fatalf("templateHashes[%q] = %q, want %q", sharedSyncIssuesPath, got, want)
	}
}

func TestUpgradeMigratesManifestV1ToV2WithoutOverwritingCustomSyncScript(t *testing.T) {
	target := t.TempDir()
	prompt, err := templates.Read("AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "AGENTS.md"), prompt, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(target, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, sharedSyncIssuesPath), []byte("#!/usr/bin/env bash\necho custom\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	v1Manifest := `{"version": 1, "agents": ["codex"]}` + "\n"
	if err := os.WriteFile(filepath.Join(target, manifestFilename), []byte(v1Manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, _, err := Upgrade(target); err != nil {
		t.Fatalf("upgrade from v1 failed: %v", err)
	}
	state, exists, err := readManifest(target)
	if err != nil || !exists {
		t.Fatalf("reading migrated manifest: exists=%v err=%v", exists, err)
	}
	if state.Version != manifestVersion || state.Framework != manifestFramework {
		t.Fatalf("unexpected migrated manifest: %+v", state)
	}
	data, err := os.ReadFile(filepath.Join(target, sharedSyncIssuesPath))
	if err != nil || !strings.Contains(string(data), "echo custom") {
		t.Fatalf("v1->v2 upgrade should preserve unhashed sync-issues.sh: %q, %v", data, err)
	}
}

func TestReadManifestRejectsUnsupportedFrameworkOrVersion(t *testing.T) {
	for _, body := range []string{
		`{"version": 3, "framework": "Wather17/Agents", "agents": ["codex"]}`,
		`{"version": 2, "framework": "Other/Repo", "agents": ["codex"]}`,
	} {
		target := t.TempDir()
		if err := os.WriteFile(filepath.Join(target, manifestFilename), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := readManifest(target); err == nil {
			t.Fatalf("expected error for manifest %s", body)
		}
	}
}
