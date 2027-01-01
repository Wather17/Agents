package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/mod/semver"
)

const (
	packagePath       = "github.com/Wather17/Agents/cmd/agent-init"
	releaseRepository = "Wather17/Agents"
	checksumAsset     = "checksums.txt"
	skipSelfUpdateEnv = "AGENT_INIT_SKIP_SELF_UPDATE"
)

type releaseMetadata struct {
	Tag          string `json:"tagName"`
	IsDraft      *bool  `json:"isDraft"`
	IsPrerelease *bool  `json:"isPrerelease"`
}

func selfUpdate(installed string) (bool, error) {
	target, err := currentExecutablePath()
	if err != nil {
		return false, err
	}
	return updateExecutable(target, installed)
}

// updateExecutable reports whether a verified release replaced the target.
func updateExecutable(target, installed string) (bool, error) {
	var installedSemver string
	if installed != "dev" {
		var err error
		installedSemver, err = comparableVersion(installed)
		if err != nil {
			return false, fmt.Errorf("reading installed version: %w", err)
		}
	}
	release, err := latestStableRelease()
	if err != nil {
		return false, err
	}
	releaseVersion, err := comparableVersion(release.Tag)
	if err != nil {
		return false, fmt.Errorf("reading stable release tag: %w", err)
	}
	if *release.IsDraft || *release.IsPrerelease || semver.Prerelease(releaseVersion) != "" {
		return false, fmt.Errorf("GitHub returned an unpublished or prerelease version: %q", release.Tag)
	}
	if installedSemver != "" && semver.Compare(releaseVersion, installedSemver) <= 0 {
		fmt.Printf("agent-init %s is up to date (latest stable release: %s).\n", installed, release.Tag)
		return false, nil
	}

	asset, err := releaseAssetName()
	if err != nil {
		return false, err
	}
	updateDir, err := os.MkdirTemp("", "agent-init-update-")
	if err != nil {
		return false, fmt.Errorf("creating update directory: %w", err)
	}
	defer os.RemoveAll(updateDir)

	fmt.Printf("Updating %s from release %s...\n", packagePath, release.Tag)
	if err := downloadReleaseAssets(updateDir, asset, release.Tag); err != nil {
		return false, err
	}
	assetPath := filepath.Join(updateDir, asset)
	checksumPath := filepath.Join(updateDir, checksumAsset)
	if err := verifyChecksum(assetPath, checksumPath, asset); err != nil {
		return false, err
	}
	if err := replaceExecutable(assetPath, target); err != nil {
		return false, err
	}
	fmt.Printf("Update complete: %s\n", target)
	return true, nil
}

func comparableVersion(raw string) (string, error) {
	version := strings.TrimPrefix(raw, "agent-init/")
	if !semver.IsValid(version) || semver.Canonical(version) != strings.TrimSuffix(version, semver.Build(version)) {
		return "", fmt.Errorf("invalid semantic version %q", raw)
	}
	return version, nil
}

func latestStableRelease() (releaseMetadata, error) {
	cmd := exec.Command(
		"gh", "release", "view", "--repo", releaseRepository,
		"--json", "tagName,isDraft,isPrerelease",
	)
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return releaseMetadata{}, fmt.Errorf("querying latest stable release with gh: %w", err)
	}
	var release releaseMetadata
	if err := json.Unmarshal(data, &release); err != nil {
		return releaseMetadata{}, fmt.Errorf("decoding stable release metadata: %w", err)
	}
	if release.IsDraft == nil || release.IsPrerelease == nil {
		return releaseMetadata{}, fmt.Errorf("incomplete stable release metadata from GitHub")
	}
	return release, nil
}

func downloadReleaseAssets(destination, asset, tag string) error {
	cmd := exec.Command(
		"gh", "release", "download", tag,
		"--repo", releaseRepository,
		"--pattern", asset,
		"--pattern", checksumAsset,
		"--dir", destination,
		"--clobber",
	)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("downloading release %s with gh: %w", tag, err)
	}
	return nil
}

func releaseAssetName() (string, error) {
	return releaseAssetNameFor(runtime.GOOS, runtime.GOARCH)
}

func releaseAssetNameFor(goos, goarch string) (string, error) {
	switch {
	case goos == "linux" && goarch == "amd64":
		return "agent-init-linux-amd64", nil
	case goos == "linux" && goarch == "arm64":
		return "agent-init-linux-arm64", nil
	case goos == "darwin" && goarch == "amd64":
		return "agent-init-darwin-amd64", nil
	case goos == "darwin" && goarch == "arm64":
		return "agent-init-darwin-arm64", nil
	case goos == "windows" && goarch == "amd64":
		return "agent-init-windows-amd64.exe", nil
	default:
		return "", fmt.Errorf("unsupported platform for self-update: %s/%s", goos, goarch)
	}
}

func verifyChecksum(assetPath, checksumPath, assetName string) error {
	checksums, err := os.Open(checksumPath)
	if err != nil {
		return fmt.Errorf("opening checksums: %w", err)
	}
	defer checksums.Close()

	var expected string
	scanner := bufio.NewScanner(checksums)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == assetName {
			expected = fields[0]
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("reading checksums: %w", err)
	}
	if expected == "" {
		return fmt.Errorf("checksum for %q not found", assetName)
	}

	asset, err := os.Open(assetPath)
	if err != nil {
		return fmt.Errorf("opening downloaded asset: %w", err)
	}
	defer asset.Close()

	hash := sha256.New()
	if _, err := io.Copy(hash, asset); err != nil {
		return fmt.Errorf("calculating checksum for %q: %w", assetName, err)
	}
	actual := fmt.Sprintf("%x", hash.Sum(nil))
	if !strings.EqualFold(expected, actual) {
		return fmt.Errorf("checksum mismatch for %q: expected %s, got %s", assetName, expected, actual)
	}
	return nil
}

func currentExecutablePath() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("finding current executable: %w", err)
	}

	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("resolving current executable: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolving executable path: %w", err)
	}
	return path, nil
}

func replaceExecutable(source, target string) error {
	input, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("opening update asset: %w", err)
	}
	defer input.Close()

	temporary, err := os.CreateTemp(filepath.Dir(target), ".agent-init-update-")
	if err != nil {
		return fmt.Errorf("creating executable temporary file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)

	if _, err := io.Copy(temporary, input); err != nil {
		temporary.Close()
		return fmt.Errorf("copying update asset: %w", err)
	}
	if err := temporary.Chmod(0o755); err != nil {
		temporary.Close()
		return fmt.Errorf("setting executable permissions: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("syncing updated executable: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("closing updated executable: %w", err)
	}

	if err := os.Rename(temporaryPath, target); err != nil {
		return fmt.Errorf("replacing current executable: %w", err)
	}
	return nil
}

func relaunchUpgradeCommand() error {
	executable, err := currentExecutablePath()
	if err != nil {
		return err
	}

	args := append([]string(nil), os.Args[1:]...)
	cmd := exec.Command(executable, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = environmentWithValue(os.Environ(), skipSelfUpdateEnv, "1")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("running updated agent-init: %w", err)
	}
	return nil
}

func environmentWithValue(environment []string, key, value string) []string {
	prefix := key + "="
	updated := make([]string, 0, len(environment)+1)
	for _, entry := range environment {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		updated = append(updated, entry)
	}
	return append(updated, prefix+value)
}
