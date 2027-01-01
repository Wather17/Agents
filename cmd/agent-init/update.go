package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	packagePath       = "github.com/Wather17/Agents/cmd/agent-init"
	releaseRepository = "Wather17/Agents"
	checksumAsset     = "checksums.txt"
	skipSelfUpdateEnv = "AGENT_INIT_SKIP_SELF_UPDATE"
	metadataTimeout   = 30 * time.Second
	downloadTimeout   = 2 * time.Minute
	maxMetadataSize   = 1 << 20  // 1 MiB
	maxChecksumSize   = 1 << 20  // 1 MiB
	maxAssetSize      = 64 << 20 // 64 MiB
)

// releaseAPIBaseURL can be overridden at link time (-X main.releaseAPIBaseURL=...)
// or in package tests to point at an httptest server without exposing a runtime
// redirect environment variable in production builds.
var releaseAPIBaseURL = "https://api.github.com"

type releaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type releaseMetadata struct {
	Tag          string         `json:"tag_name"`
	IsDraft      *bool          `json:"draft"`
	IsPrerelease *bool          `json:"prerelease"`
	Assets       []releaseAsset `json:"assets"`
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
	release, err := latestStableRelease(installed)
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
	if err := downloadReleaseAssets(updateDir, asset, release, installed); err != nil {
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

func githubToken() string {
	if token := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); token != "" {
		return token
	}
	return strings.TrimSpace(os.Getenv("GH_TOKEN"))
}

func parseAPIBaseURL() (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimRight(releaseAPIBaseURL, "/"))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid release API base URL %q", releaseAPIBaseURL)
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
		return nil, fmt.Errorf("insecure release API URL scheme %q", parsed.Scheme)
	}
	return parsed, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func validateDownloadURL(rawURL string, apiBase *url.URL) (*url.URL, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("invalid release asset URL %q", rawURL)
	}
	if parsed.Scheme == "https" {
		return parsed, nil
	}
	if parsed.Scheme == "http" && apiBase.Scheme == "http" && isLoopbackHost(apiBase.Hostname()) && isLoopbackHost(parsed.Hostname()) {
		return parsed, nil
	}
	return nil, fmt.Errorf("refusing insecure release asset download URL scheme %q", parsed.Scheme)
}

func newHTTPClient(timeout time.Duration, apiHost string) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("stopped after 10 redirects")
			}
			// Never forward GitHub API credentials to other hosts (e.g., CDN/S3).
			if !strings.EqualFold(req.URL.Host, apiHost) {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}

func httpStatusError(action string, resp *http.Response) error {
	if resp.StatusCode == http.StatusTooManyRequests ||
		(resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0") {
		return fmt.Errorf("%s: GitHub API rate limit exceeded (HTTP %d); set GITHUB_TOKEN or GH_TOKEN, or run upgrade with --no-self-update", action, resp.StatusCode)
	}
	return fmt.Errorf("%s: GitHub returned HTTP %d %s", action, resp.StatusCode, http.StatusText(resp.StatusCode))
}

func latestStableRelease(installed string) (releaseMetadata, error) {
	apiBase, err := parseAPIBaseURL()
	if err != nil {
		return releaseMetadata{}, err
	}
	endpoint := fmt.Sprintf("%s/repos/%s/releases/latest", apiBase.String(), releaseRepository)
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return releaseMetadata{}, fmt.Errorf("building release metadata request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "agent-init/"+installed)
	if token := githubToken(); token != "" && strings.EqualFold(req.URL.Host, apiBase.Host) {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := newHTTPClient(metadataTimeout, apiBase.Host)
	resp, err := client.Do(req)
	if err != nil {
		return releaseMetadata{}, fmt.Errorf("querying latest stable release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return releaseMetadata{}, httpStatusError("querying latest stable release", resp)
	}
	data, err := readLimited(resp.Body, maxMetadataSize, "release metadata")
	if err != nil {
		return releaseMetadata{}, fmt.Errorf("reading stable release metadata: %w", err)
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

func downloadReleaseAssets(destination, asset string, release releaseMetadata, installed string) error {
	apiBase, err := parseAPIBaseURL()
	if err != nil {
		return err
	}

	assetURL, err := findReleaseAssetURL(release, asset)
	if err != nil {
		return err
	}
	checksumURL, err := findReleaseAssetURL(release, checksumAsset)
	if err != nil {
		return err
	}

	if err := downloadAsset(assetURL, filepath.Join(destination, asset), asset, maxAssetSize, apiBase, installed); err != nil {
		return err
	}
	if err := downloadAsset(checksumURL, filepath.Join(destination, checksumAsset), checksumAsset, maxChecksumSize, apiBase, installed); err != nil {
		return err
	}
	return nil
}

func findReleaseAssetURL(release releaseMetadata, name string) (string, error) {
	for _, entry := range release.Assets {
		if entry.Name == name && entry.BrowserDownloadURL != "" {
			return entry.BrowserDownloadURL, nil
		}
	}
	return "", fmt.Errorf("release %s is missing expected asset %q", release.Tag, name)
}

func downloadAsset(rawURL, destination, assetName string, maxBytes int64, apiBase *url.URL, installed string) error {
	targetURL, err := validateDownloadURL(rawURL, apiBase)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", assetName, err)
	}

	req, err := http.NewRequest(http.MethodGet, targetURL.String(), nil)
	if err != nil {
		return fmt.Errorf("building download request for %s: %w", assetName, err)
	}
	req.Header.Set("User-Agent", "agent-init/"+installed)
	if token := githubToken(); token != "" && strings.EqualFold(req.URL.Host, apiBase.Host) {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := newHTTPClient(downloadTimeout, apiBase.Host)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("downloading %s: %w", assetName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return httpStatusError("downloading "+assetName, resp)
	}

	out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("creating file for %s: %w", assetName, err)
	}
	written, err := io.Copy(out, io.LimitReader(resp.Body, maxBytes+1))
	closeErr := out.Close()
	if err != nil {
		return fmt.Errorf("saving %s: %w", assetName, err)
	}
	if closeErr != nil {
		return fmt.Errorf("closing %s: %w", assetName, closeErr)
	}
	if written > maxBytes {
		return fmt.Errorf("downloading %s: response exceeded maximum allowed size (%d bytes)", assetName, maxBytes)
	}
	return nil
}

func readLimited(reader io.Reader, maxBytes int64, label string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%s exceeded maximum allowed size (%d bytes)", label, maxBytes)
	}
	return data, nil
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

func stageExecutable(source, target string) (string, error) {
	input, err := os.Open(source)
	if err != nil {
		return "", fmt.Errorf("opening update asset: %w", err)
	}
	defer input.Close()

	temporary, err := os.CreateTemp(filepath.Dir(target), ".agent-init-update-")
	if err != nil {
		return "", fmt.Errorf("creating executable temporary file: %w", err)
	}
	temporaryPath := temporary.Name()
	keepTemporary := false
	defer func() {
		if !keepTemporary {
			_ = os.Remove(temporaryPath)
		}
	}()

	if _, err := io.Copy(temporary, input); err != nil {
		temporary.Close()
		return "", fmt.Errorf("copying update asset: %w", err)
	}
	if err := temporary.Chmod(0o755); err != nil {
		temporary.Close()
		return "", fmt.Errorf("setting executable permissions: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return "", fmt.Errorf("syncing updated executable: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return "", fmt.Errorf("closing updated executable: %w", err)
	}

	keepTemporary = true
	return temporaryPath, nil
}

func chooseBackupExecutablePath(target string, pid int, remove func(string) error) string {
	candidates := []string{
		target + ".old",
		fmt.Sprintf("%s.%d.old", target, pid),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		} else if err == nil {
			if remove(candidate) == nil {
				return candidate
			}
		}
	}
	for seq := 1; ; seq++ {
		candidate := fmt.Sprintf("%s.%d-%s.old", target, pid, strconv.Itoa(seq))
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
}

func renameAsideExecutable(temporaryPath, target string, pid int, rename func(string, string) error, remove func(string) error) error {
	backupPath := chooseBackupExecutablePath(target, pid, remove)
	if err := rename(target, backupPath); err != nil {
		return fmt.Errorf("backing up current executable to %s: %w", backupPath, err)
	}
	if err := rename(temporaryPath, target); err != nil {
		if rbErr := rename(backupPath, target); rbErr != nil {
			return fmt.Errorf("replacing current executable failed (%v); rollback from backup %s also failed: %w", err, backupPath, rbErr)
		}
		return fmt.Errorf("replacing current executable (restored original): %w", err)
	}
	// Best effort: on Windows the old image may stay locked until this process exits.
	_ = remove(backupPath)
	return nil
}

func cleanupOldExecutablesFor(exePath string) {
	dir := filepath.Dir(exePath)
	base := filepath.Base(exePath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	exactBackup := base + ".old"
	prefix := base + "."
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		isIndexedBackup := strings.HasPrefix(name, prefix) &&
			strings.HasSuffix(name, ".old") &&
			strings.TrimSuffix(strings.TrimPrefix(name, prefix), ".old") != ""
		if name == exactBackup || isIndexedBackup {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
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
