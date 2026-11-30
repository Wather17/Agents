package installer

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wather17/Agents/internal/templates"
)

func TestInstallAndUpgradePreservePromptMemory(t *testing.T) {
	target := t.TempDir()
	for _, agent := range []templates.Agent{templates.Codex, templates.OpenCode, templates.Claude, templates.Antigravity} {
		if _, _, err := Install(Options{TargetPath: target, Agent: agent}); err != nil {
			t.Fatal(err)
		}
	}

	notes := map[string]string{
		"AGENTS.md": "- Ação principal  \r\n  - Não remova a linha vazia.\r\n\r\n",
		"CLAUDE.md": "- Segunda configuração.\n",
		"GEMINI.md": "",
	}
	for prompt, content := range notes {
		current := readPromptFixture(t, filepath.Join(target, prompt))
		block, err := findMemoryBlock(current)
		if err != nil || block.start < 0 || block.end != block.start || !bytes.HasSuffix(current, []byte(memoryEnd+"\n")) {
			t.Fatalf("expected an empty memory block at the end of %s: %v", prompt, err)
		}
		old := "# instruções antigas\r\n" + memoryStart + "\r\n" + content + memoryEnd + "\r\n"
		writeUpgradeFixture(t, target, prompt, []byte(old))
	}

	changed, _, err := Upgrade(target)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, update := range changed {
		counts[filepath.Base(update.Path)]++
		if update.BackupPath != "" {
			t.Fatalf("valid memory block should not produce a migration backup: %s", update.BackupPath)
		}
	}
	for prompt, want := range notes {
		if counts[prompt] != 1 {
			t.Fatalf("%s updated %d times, want one", prompt, counts[prompt])
		}
		current := readPromptFixture(t, filepath.Join(target, prompt))
		block, err := findMemoryBlock(current)
		if err != nil || block.start < 0 || string(current[block.start:block.end]) != want {
			t.Fatalf("memory changed in %s: %v", prompt, err)
		}
		if bytes.Contains(current, []byte("instruções antigas")) {
			t.Fatalf("managed text was not replaced in %s", prompt)
		}
	}

	opts := Options{TargetPath: target, Agent: templates.Codex}
	if installed, _, err := Install(opts); err != nil || len(installed) != 0 {
		t.Fatalf("local memory should be compatible with reinstall: %v, %v", installed, err)
	}
	promptPath := filepath.Join(target, "AGENTS.md")
	current := readPromptFixture(t, promptPath)
	writeUpgradeFixture(t, target, "AGENTS.md", append([]byte("# prefix local\n"), current...))
	opts.Force = true
	if _, _, err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := readPromptFixture(t, promptPath); !bytes.Equal(got, current) {
		t.Fatal("forced installation changed memory or left the prefix in place")
	}
}

func TestUpgradeBacksUpEachLegacyPromptOnce(t *testing.T) {
	target := t.TempDir()
	for _, agent := range []templates.Agent{templates.Codex, templates.OpenCode, templates.Claude} {
		if _, _, err := Install(Options{TargetPath: target, Agent: agent}); err != nil {
			t.Fatal(err)
		}
	}
	old := map[string][]byte{
		"AGENTS.md": []byte("instruções locais\r\n\r\n"),
		"CLAUDE.md": {},
	}
	for prompt, content := range old {
		writeUpgradeFixture(t, target, prompt, content)
	}

	installed, _, err := Upgrade(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(installed) != len(old) {
		t.Fatalf("unexpected updated files: %v", installed)
	}
	for _, result := range installed {
		prompt := filepath.Base(result.Path)
		if filepath.Dir(result.BackupPath) != filepath.Join(target, backupsDir) ||
			!strings.HasPrefix(filepath.Base(result.BackupPath), prompt+"-") {
			t.Fatalf("unexpected backup for %s: %q", prompt, result.BackupPath)
		}
		if backup := readPromptFixture(t, result.BackupPath); !bytes.Equal(backup, old[prompt]) {
			t.Fatalf("backup differs from the original %s", prompt)
		}
	}
	if installed, _, err := Upgrade(target); err != nil || len(installed) != 0 {
		t.Fatalf("unexpected result on second upgrade: %v, %v", installed, err)
	}
	if backups, err := os.ReadDir(filepath.Join(target, backupsDir)); err != nil || len(backups) != len(old) {
		t.Fatalf("expected original backups only: %v, %v", backups, err)
	}
}

func TestForceIsRequiredToMigrateLegacyPromptDuringInstall(t *testing.T) {
	target := t.TempDir()
	old := []byte("prompt particular com espaços  \n")
	writeUpgradeFixture(t, target, "AGENTS.md", old)
	opts := Options{TargetPath: target, Agent: templates.Codex}

	if _, _, err := Install(opts); err == nil {
		t.Fatal("expected conflict without force")
	}
	if _, err := os.Stat(filepath.Join(target, backupsDir)); !os.IsNotExist(err) {
		t.Fatalf("unapproved migration left a backup: %v", err)
	}
	opts.Force = true
	installed, _, err := Install(opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := readPromptFixture(t, installed[0].BackupPath); !bytes.Equal(got, old) {
		t.Fatalf("legacy backup changed: %q", got)
	}
	check := readPromptFixture(t, installed[0].Path)
	if block, err := findMemoryBlock(check); err != nil || block.start < 0 || block.start != block.end {
		t.Fatalf("fresh memory after migration is invalid: %v", err)
	}
}

func TestInvalidPromptMemoryIsPreserved(t *testing.T) {
	for name, invalid := range map[string]string{
		"missing start": memoryEnd,
		"missing end":   memoryStart,
		"inverted":      memoryEnd + "\n" + memoryStart,
		"two starts":    memoryStart + "\n" + memoryStart + "\n" + memoryEnd,
		"two ends":      memoryStart + "\n" + memoryEnd + "\n" + memoryEnd,
	} {
		t.Run(name, func(t *testing.T) {
			target := t.TempDir()
			opts := Options{TargetPath: target, Agent: templates.Codex, Force: true}
			if _, _, err := Install(opts); err != nil {
				t.Fatal(err)
			}
			content := []byte(invalid + "\n")
			writeUpgradeFixture(t, target, "AGENTS.md", content)
			path := filepath.Join(target, "AGENTS.md")
			_, _, installErr := Install(opts)
			_, _, upgradeErr := Upgrade(target)
			for _, err := range []error{installErr, upgradeErr} {
				if err == nil || !strings.Contains(err.Error(), path) {
					t.Fatalf("expected diagnostic naming %s, got %v", path, err)
				}
			}
			if got := readPromptFixture(t, path); !bytes.Equal(got, content) {
				t.Fatalf("invalid prompt changed: %q", got)
			}
		})
	}
}

func TestFailedPromptBackupLeavesOriginalUntouched(t *testing.T) {
	target := t.TempDir()
	opts := Options{TargetPath: target, Agent: templates.Codex, Force: true}
	if _, _, err := Install(opts); err != nil {
		t.Fatal(err)
	}
	old := []byte("legacy prompt")
	writeUpgradeFixture(t, target, "AGENTS.md", old)
	writeUpgradeFixture(t, target, backupsDir, []byte("regular file"))
	path := filepath.Join(target, "AGENTS.md")
	_, _, installErr := Install(opts)
	_, _, upgradeErr := Upgrade(target)
	for _, err := range []error{installErr, upgradeErr} {
		if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), backupsDir) {
			t.Fatalf("expected the backup failure and prompt path, got %v", err)
		}
	}
	if got := readPromptFixture(t, path); !bytes.Equal(got, old) {
		t.Fatalf("failed backup changed the original: %q", got)
	}
}

func readPromptFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
