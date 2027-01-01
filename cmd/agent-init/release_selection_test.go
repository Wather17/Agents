package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	versioned := &debug.BuildInfo{Main: debug.Module{Version: "v0.5.0"}}
	local := &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}
	const pseudo = "v0.0.0-20260102030405-0123456789ab"
	localPseudo := &debug.BuildInfo{
		Main:     debug.Module{Version: pseudo},
		Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "0123456789ab"}},
	}
	modulePseudo := &debug.BuildInfo{Main: debug.Module{Version: pseudo}}
	dirty := &debug.BuildInfo{
		Main:     debug.Module{Version: "v0.5.0+dirty"},
		Settings: []debug.BuildSetting{{Key: "vcs.modified", Value: "true"}},
	}
	for _, tc := range []struct {
		link string
		info *debug.BuildInfo
		want string
	}{
		{"v1.2.3", versioned, "v1.2.3"},
		{"dev", versioned, "v0.5.0"},
		{"dev", local, "dev"},
		{"dev", localPseudo, "dev"},
		{"dev", modulePseudo, pseudo},
		{"dev", dirty, "dev"},
		{"", nil, "dev"},
	} {
		if got := resolveVersion(tc.link, tc.info); got != tc.want {
			t.Errorf("resolveVersion(%q, %v) = %q, want %q", tc.link, tc.info, got, tc.want)
		}
	}
}

func TestUpdateSelectsStableVersionBeforeDownload(t *testing.T) {
	for _, tc := range []struct {
		name, installed, tag string
		wantDownload         bool
	}{
		{"older", "v0.10.0", "agent-init/v0.9.0", false},
		{"equivalent legacy tag", "v0.5.0", "agent-init/v0.5.0", false},
		{"newer legacy tag", "v0.9.0", "agent-init/v0.10.0", true},
		{"newer root tag", "agent-init/v0.5.0", "v0.6.0", true},
		{"explicit development update", "dev", "v0.6.0", true},
		{"stable release supersedes prerelease", "v0.6.0-rc.1", "v0.6.0", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := prepareReleaseFixture(t, tc.tag)
			updated, err := updateExecutable(fx.target, tc.installed)
			if err != nil || updated != tc.wantDownload {
				t.Fatalf("update = %t, %v, want %t", updated, err, tc.wantDownload)
			}

			wantCalls, wantBytes := []string{"view"}, "original executable"
			if tc.wantDownload {
				wantCalls = append(wantCalls, "download "+fx.asset, "download checksums.txt")
				wantBytes = "replacement executable"
			}
			assertCalls(t, fx.calls(), wantCalls)
			assertFileText(t, fx.target, wantBytes)
		})
	}
}

func TestUpdateRejectsInvalidReleaseBeforeReplacing(t *testing.T) {
	for _, tc := range []struct {
		name, metadata string
		status         int
		headers        map[string]string
		badChecksum    bool
		wantCalls      []string
		wantErr        string
	}{
		{name: "invalid JSON", metadata: "{", status: http.StatusOK, wantCalls: []string{"view"}, wantErr: "decoding stable release metadata"},
		{name: "missing stability flags", metadata: `{"tag_name":"v0.6.0"}`, status: http.StatusOK, wantCalls: []string{"view"}, wantErr: "incomplete stable release metadata"},
		{name: "invalid tag", metadata: `{"tag_name":"v0.6","draft":false,"prerelease":false}`, status: http.StatusOK, wantCalls: []string{"view"}, wantErr: "invalid semantic version"},
		{name: "draft", metadata: `{"tag_name":"v0.6.0","draft":true,"prerelease":false}`, status: http.StatusOK, wantCalls: []string{"view"}, wantErr: "unpublished or prerelease"},
		{name: "prerelease", metadata: `{"tag_name":"v0.6.0-rc.1","draft":false,"prerelease":true}`, status: http.StatusOK, wantCalls: []string{"view"}, wantErr: "unpublished or prerelease"},
		{name: "query HTTP error", status: http.StatusInternalServerError, wantCalls: []string{"view"}, wantErr: "HTTP 500"},
		{name: "rate limit 403", status: http.StatusForbidden, headers: map[string]string{"X-RateLimit-Remaining": "0"}, wantCalls: []string{"view"}, wantErr: "rate limit exceeded"},
		{name: "missing asset", metadata: `{"tag_name":"v0.6.0","draft":false,"prerelease":false,"assets":[]}`, status: http.StatusOK, wantCalls: []string{"view"}, wantErr: "missing expected asset"},
		{name: "checksum mismatch", status: http.StatusOK, badChecksum: true, wantCalls: []string{"view", "download-asset", "download checksums.txt"}, wantErr: "checksum mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := prepareReleaseFixture(t, "v0.6.0")
			fx.setMetadataResponse(tc.status, tc.metadata, tc.headers)
			fx.setBadChecksum(tc.badChecksum)

			wantCalls := make([]string, len(tc.wantCalls))
			for i, c := range tc.wantCalls {
				if c == "download-asset" {
					wantCalls[i] = "download " + fx.asset
				} else {
					wantCalls[i] = c
				}
			}

			updated, err := updateExecutable(fx.target, "v0.5.0")
			if updated || err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected rejection %q before replacing: %t, %v", tc.wantErr, updated, err)
			}
			assertCalls(t, fx.calls(), wantCalls)
			assertFileText(t, fx.target, "original executable")
		})
	}
}

func TestUpdateStripsAuthorizationHeaderOnCrossHostRedirect(t *testing.T) {
	var cdnAuth string
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("replacement executable"))
	}))
	defer cdn.Close()

	var apiAuth string
	fx := prepareReleaseFixture(t, "v0.6.0")
	fx.onView = func(r *http.Request) {
		apiAuth = r.Header.Get("Authorization")
	}
	fx.assetRedirectURL = cdn.URL + "/asset"

	t.Setenv("GITHUB_TOKEN", "preferred-token")
	t.Setenv("GH_TOKEN", "fallback-token")

	updated, err := updateExecutable(fx.target, "v0.5.0")
	if err != nil || !updated {
		t.Fatalf("update failed: updated=%t err=%v", updated, err)
	}
	if apiAuth != "Bearer preferred-token" {
		t.Fatalf("expected GITHUB_TOKEN sent to API host, got %q", apiAuth)
	}
	if cdnAuth != "" {
		t.Fatalf("Authorization header leaked on cross-host redirect: %q", cdnAuth)
	}
	assertFileText(t, fx.target, "replacement executable")
}

func TestUpdateRejectsInsecureHTTPDownloadOutsideLoopback(t *testing.T) {
	fx := prepareReleaseFixture(t, "v0.6.0")
	fx.setMetadataResponse(http.StatusOK, fmt.Sprintf(
		`{"tag_name":"v0.6.0","draft":false,"prerelease":false,"assets":[{"name":%q,"browser_download_url":"http://example.com/bin"},{"name":"checksums.txt","browser_download_url":"http://example.com/checksums.txt"}]}`,
		fx.asset,
	), nil)

	updated, err := updateExecutable(fx.target, "v0.5.0")
	if updated || err == nil || !strings.Contains(err.Error(), "insecure release asset download URL") {
		t.Fatalf("expected insecure download URL rejection, got updated=%t err=%v", updated, err)
	}
}

func TestGitHubTokenFallbackOrder(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "fallback-token")
	if got := githubToken(); got != "fallback-token" {
		t.Fatalf("expected GH_TOKEN fallback, got %q", got)
	}
	t.Setenv("GITHUB_TOKEN", "primary-token")
	if got := githubToken(); got != "primary-token" {
		t.Fatalf("expected GITHUB_TOKEN precedence, got %q", got)
	}
}

func TestUpgradeDoesNotRelaunchWhenNoReplacementIsNeeded(t *testing.T) {
	for _, tc := range []struct {
		name, version string
		options       []string
		wantQuery     bool
	}{
		{"current release", "v0.5.0", nil, true},
		{"explicit local templates", "v0.5.0", []string{"--no-self-update"}, false},
		{"development build", "dev", nil, false},
		{"relaunched executable", "v0.5.0", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := prepareReleaseFixture(t, "agent-init/v0.5.0")
			oldVersion, oldRelaunch := Version, relaunchUpgrade
			t.Cleanup(func() { Version, relaunchUpgrade = oldVersion, oldRelaunch })
			Version = tc.version
			relaunchUpgrade = func() error {
				t.Fatal("upgrade unexpectedly relaunched")
				return nil
			}
			t.Setenv(skipSelfUpdateEnv, "")
			if tc.name == "relaunched executable" {
				t.Setenv(skipSelfUpdateEnv, "1")
			}

			project := t.TempDir()
			if err := runInstall("codex", project, false, true); err != nil {
				t.Fatal(err)
			}
			skill := filepath.Join(project, ".agents", "skills", "audit-issues", "SKILL.md")
			if err := os.Remove(skill); err != nil {
				t.Fatal(err)
			}
			runUpgradeForTest(t, project, append([]string{"--no-commit"}, tc.options...)...)
			if _, err := os.Stat(skill); err != nil {
				t.Fatalf("upgrade should restore missing skill: %v", err)
			}
			if tc.wantQuery {
				assertCalls(t, fx.calls(), []string{"view"})
			} else {
				assertCalls(t, fx.calls(), nil)
			}
		})
	}
}

type releaseFixture struct {
	mu               sync.Mutex
	server           *httptest.Server
	target           string
	asset            string
	tag              string
	assetBytes       []byte
	badChecksum      bool
	metaStatus       int
	metaBody         string
	metaHeaders      map[string]string
	assetRedirectURL string
	onView           func(*http.Request)
	log              []string
}

func (fx *releaseFixture) setMetadataResponse(status int, body string, headers map[string]string) {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	fx.metaStatus = status
	fx.metaBody = body
	fx.metaHeaders = headers
}

func (fx *releaseFixture) setBadChecksum(bad bool) {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	fx.badChecksum = bad
}

func (fx *releaseFixture) setAssetBytes(data []byte) {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	fx.assetBytes = data
}

func (fx *releaseFixture) calls() []string {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	out := make([]string, len(fx.log))
	copy(out, fx.log)
	return out
}

func (fx *releaseFixture) clearCalls() {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	fx.log = nil
}

func prepareReleaseFixture(t *testing.T, tag string) *releaseFixture {
	t.Helper()
	asset, err := releaseAssetName()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "installed")
	if err := os.WriteFile(target, []byte("original executable"), 0o755); err != nil {
		t.Fatal(err)
	}

	fx := &releaseFixture{
		target:     target,
		asset:      asset,
		tag:        tag,
		assetBytes: []byte("replacement executable"),
		metaStatus: http.StatusOK,
	}

	fx.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + releaseRepository + "/releases/latest":
			fx.mu.Lock()
			fx.log = append(fx.log, "view")
			status, body, headers, onView := fx.metaStatus, fx.metaBody, fx.metaHeaders, fx.onView
			curTag, curAsset := fx.tag, fx.asset
			fx.mu.Unlock()

			if onView != nil {
				onView(r)
			}
			for k, v := range headers {
				w.Header().Set(k, v)
			}
			if status != http.StatusOK {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(body))
				return
			}
			if body != "" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
				return
			}
			payload := map[string]any{
				"tag_name":   curTag,
				"draft":      false,
				"prerelease": false,
				"assets": []map[string]string{
					{"name": curAsset, "browser_download_url": fx.server.URL + "/download/" + curAsset},
					{"name": checksumAsset, "browser_download_url": fx.server.URL + "/download/" + checksumAsset},
				},
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(payload)

		case "/download/" + asset:
			fx.mu.Lock()
			fx.log = append(fx.log, "download "+fx.asset)
			data, redir := fx.assetBytes, fx.assetRedirectURL
			fx.mu.Unlock()
			if redir != "" {
				http.Redirect(w, r, redir, http.StatusFound)
				return
			}
			_, _ = w.Write(data)

		case "/download/" + checksumAsset:
			fx.mu.Lock()
			fx.log = append(fx.log, "download "+checksumAsset)
			data, bad, curAsset := fx.assetBytes, fx.badChecksum, fx.asset
			fx.mu.Unlock()
			if bad {
				_, _ = fmt.Fprintf(w, "invalid  %s\n", curAsset)
				return
			}
			digest := sha256.Sum256(data)
			_, _ = fmt.Fprintf(w, "%x  %s\n", digest, curAsset)

		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(fx.server.Close)

	previousBase := releaseAPIBaseURL
	releaseAPIBaseURL = fx.server.URL
	t.Cleanup(func() { releaseAPIBaseURL = previousBase })

	return fx
}

func assertCalls(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

func assertFileText(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("%s = %q, %v, want %q", path, data, err, want)
	}
}
