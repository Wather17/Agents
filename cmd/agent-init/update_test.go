package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseAssetNameFor(t *testing.T) {
	tests := []struct {
		name   string
		goos   string
		goarch string
		want   string
	}{
		{name: "linux amd64", goos: "linux", goarch: "amd64", want: "agent-init-linux-amd64"},
		{name: "linux arm64", goos: "linux", goarch: "arm64", want: "agent-init-linux-arm64"},
		{name: "darwin amd64", goos: "darwin", goarch: "amd64", want: "agent-init-darwin-amd64"},
		{name: "darwin arm64", goos: "darwin", goarch: "arm64", want: "agent-init-darwin-arm64"},
		{name: "windows amd64", goos: "windows", goarch: "amd64", want: "agent-init-windows-amd64.exe"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := releaseAssetNameFor(tt.goos, tt.goarch)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("releaseAssetNameFor(%q, %q) = %q, want %q", tt.goos, tt.goarch, got, tt.want)
			}
		})
	}
}

func TestReleaseAssetNameForRejectsUnsupportedPlatform(t *testing.T) {
	if _, err := releaseAssetNameFor("freebsd", "amd64"); err == nil {
		t.Fatal("expected unsupported platform error")
	}
}

func TestVerifyChecksum(t *testing.T) {
	target := t.TempDir()
	assetName := "agent-init-linux-amd64"
	assetPath := filepath.Join(target, assetName)
	checksumPath := filepath.Join(target, "checksums.txt")
	content := []byte("agent-init release binary")
	if err := os.WriteFile(assetPath, content, 0o644); err != nil {
		t.Fatalf("failed to create asset: %v", err)
	}
	digest := sha256.Sum256(content)
	checksums := fmt.Sprintf("%x  %s\n", digest, assetName)
	if err := os.WriteFile(checksumPath, []byte(checksums), 0o644); err != nil {
		t.Fatalf("failed to create checksums: %v", err)
	}

	if err := verifyChecksum(assetPath, checksumPath, assetName); err != nil {
		t.Fatalf("valid checksum should pass: %v", err)
	}

	if err := os.WriteFile(assetPath, []byte("tampered binary"), 0o644); err != nil {
		t.Fatalf("failed to tamper asset: %v", err)
	}
	if err := verifyChecksum(assetPath, checksumPath, assetName); err == nil {
		t.Fatal("tampered asset should fail checksum verification")
	}
}

func TestVerifyChecksumRequiresAssetEntry(t *testing.T) {
	target := t.TempDir()
	assetPath := filepath.Join(target, "agent-init-linux-amd64")
	checksumPath := filepath.Join(target, "checksums.txt")
	if err := os.WriteFile(assetPath, []byte("binary"), 0o644); err != nil {
		t.Fatalf("failed to create asset: %v", err)
	}
	if err := os.WriteFile(checksumPath, []byte("deadbeef  another-file\n"), 0o644); err != nil {
		t.Fatalf("failed to create checksums: %v", err)
	}

	if err := verifyChecksum(assetPath, checksumPath, filepath.Base(assetPath)); err == nil {
		t.Fatal("missing asset checksum entry should fail")
	}
}

func TestReplaceExecutable(t *testing.T) {
	target := t.TempDir()
	sourcePath := filepath.Join(target, "downloaded")
	targetPath := filepath.Join(target, "agent-init")
	if err := os.WriteFile(sourcePath, []byte("new binary"), 0o644); err != nil {
		t.Fatalf("failed to create source: %v", err)
	}
	if err := os.WriteFile(targetPath, []byte("old binary"), 0o755); err != nil {
		t.Fatalf("failed to create target: %v", err)
	}

	if err := replaceExecutable(sourcePath, targetPath); err != nil {
		t.Fatalf("replaceExecutable should succeed: %v", err)
	}
	content, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatalf("failed to read replaced executable: %v", err)
	}
	if string(content) != "new binary" {
		t.Errorf("replaced executable content = %q, want %q", content, "new binary")
	}
	info, err := os.Stat(targetPath)
	if err != nil {
		t.Fatalf("failed to stat replaced executable: %v", err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Error("replaced executable should be executable")
	}
}

func TestEnvironmentWithValueReplacesExistingValue(t *testing.T) {
	environment := []string{"PATH=/bin", "AGENT_INIT_SKIP_SELF_UPDATE=0", "HOME=/tmp"}
	updated := environmentWithValue(environment, "AGENT_INIT_SKIP_SELF_UPDATE", "1")
	joined := strings.Join(updated, "\n")
	if strings.Contains(joined, "AGENT_INIT_SKIP_SELF_UPDATE=0") {
		t.Error("old environment value should be removed")
	}
	if !strings.Contains(joined, "AGENT_INIT_SKIP_SELF_UPDATE=1") {
		t.Error("new environment value should be present")
	}
}

func TestRenameAsideExecutableSuccess(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "agent-init.exe")
	temp := filepath.Join(dir, ".agent-init-update-1")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(temp, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := renameAsideExecutable(temp, target, 4242, os.Rename, os.Remove); err != nil {
		t.Fatalf("expected rename-aside replacement to succeed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("reading target: %v", err)
	}
	if string(got) != "new" {
		t.Fatalf("target content = %q, want %q", got, "new")
	}
	if _, err := os.Stat(target + ".old"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected backup to be removed, stat err = %v", err)
	}
}

func TestRenameAsideExecutableFallsBackWhenOldLocked(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "agent-init.exe")
	lockedOld := target + ".old"
	pidOld := fmt.Sprintf("%s.%d.old", target, 4242)
	temp := filepath.Join(dir, ".agent-init-update-1")
	for path, data := range map[string]string{
		target:    "old",
		lockedOld: "still-in-use",
		temp:      "new",
	} {
		if err := os.WriteFile(path, []byte(data), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	var removed []string
	remove := func(path string) error {
		removed = append(removed, path)
		if path == lockedOld {
			return errors.New("sharing violation")
		}
		return os.Remove(path)
	}

	if err := renameAsideExecutable(temp, target, 4242, os.Rename, remove); err != nil {
		t.Fatalf("expected fallback rename-aside to succeed: %v", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "new" {
		t.Fatalf("target content = %q, err = %v; want %q", got, err, "new")
	}
	if got, err := os.ReadFile(lockedOld); err != nil || string(got) != "still-in-use" {
		t.Fatalf("locked backup was altered: %q, err = %v", got, err)
	}
	if len(removed) < 2 || removed[len(removed)-1] != pidOld {
		t.Fatalf("expected pid backup %q to be cleaned up, got removes %v", pidOld, removed)
	}
}

func TestRenameAsideExecutableRollsBackOnReplaceFailure(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "agent-init.exe")
	temp := filepath.Join(dir, ".agent-init-update-1")
	if err := os.WriteFile(target, []byte("original"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(temp, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}

	rename := func(oldpath, newpath string) error {
		if oldpath == temp && newpath == target {
			return errors.New("injected rename failure")
		}
		return os.Rename(oldpath, newpath)
	}

	err := renameAsideExecutable(temp, target, 4242, rename, os.Remove)
	if err == nil || !strings.Contains(err.Error(), "restored original") {
		t.Fatalf("expected rollback error, got %v", err)
	}
	got, readErr := os.ReadFile(target)
	if readErr != nil || string(got) != "original" {
		t.Fatalf("target after rollback = %q, err = %v; want %q", got, readErr, "original")
	}
	if _, statErr := os.Stat(target + ".old"); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected backup to be restored away, stat err = %v", statErr)
	}
}

func TestRenameAsideExecutableReportsBackupWhenRollbackFails(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "agent-init.exe")
	temp := filepath.Join(dir, ".agent-init-update-1")
	backup := target + ".old"
	if err := os.WriteFile(target, []byte("original"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(temp, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}

	rename := func(oldpath, newpath string) error {
		if oldpath == temp && newpath == target {
			return errors.New("replace failed")
		}
		if oldpath == backup && newpath == target {
			return errors.New("rollback failed")
		}
		return os.Rename(oldpath, newpath)
	}

	err := renameAsideExecutable(temp, target, 4242, rename, os.Remove)
	if err == nil || !strings.Contains(err.Error(), backup) {
		t.Fatalf("expected error referencing backup path %q, got %v", backup, err)
	}
	got, readErr := os.ReadFile(backup)
	if readErr != nil || string(got) != "original" {
		t.Fatalf("backup content = %q, err = %v; want %q", got, readErr, "original")
	}
}

func TestCleanupOldExecutablesFor(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "agent-init.exe")
	shouldRemove := []string{
		"agent-init.exe.old",
		"agent-init.exe.1234.old",
		"agent-init.exe.1234-1.old",
	}
	shouldKeep := []string{
		"agent-init.exe",
		"agent-init.exe..old",
		"agent-init.exe.old.bak",
		"agent-init-extra.exe.old",
		"other.old",
	}
	for _, name := range append(append([]string(nil), shouldRemove...), shouldKeep...) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dirBackup := filepath.Join(dir, "agent-init.exe.dir.old")
	if err := os.Mkdir(dirBackup, 0o755); err != nil {
		t.Fatal(err)
	}

	cleanupOldExecutablesFor(exe)
	cleanupOldExecutablesFor(filepath.Join(dir, "nonexistent", "agent-init.exe"))

	for _, name := range shouldRemove {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("expected %s to be removed, stat err = %v", name, err)
		}
	}
	for _, name := range shouldKeep {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("expected %s to be preserved, stat err = %v", name, err)
		}
	}
	if _, err := os.Stat(dirBackup); err != nil {
		t.Errorf("expected directory %s to be preserved, stat err = %v", dirBackup, err)
	}
}
