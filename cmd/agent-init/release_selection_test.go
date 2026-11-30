package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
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
			target, calls := prepareReleaseFixture(t, tc.tag)
			updated, err := updateExecutable(target, tc.installed)
			if err != nil || updated != tc.wantDownload {
				t.Fatalf("update = %t, %v, want %t", updated, err, tc.wantDownload)
			}

			wantCalls, wantBytes := "view\n", "original executable"
			if tc.wantDownload {
				wantCalls += "download " + tc.tag + "\n"
				wantBytes = "replacement executable"
			}
			assertFileText(t, calls, wantCalls)
			assertFileText(t, target, wantBytes)
		})
	}
}

func TestUpdateRejectsInvalidReleaseBeforeReplacing(t *testing.T) {
	for _, tc := range []struct {
		name, metadata, flags, wantCalls, wantErr string
	}{
		{"invalid JSON", "{", "", "view\n", "decoding stable release metadata"},
		{"missing stability flags", `{"tagName":"v0.6.0"}`, "", "view\n", "incomplete stable release metadata"},
		{"invalid tag", `{"tagName":"v0.6","isDraft":false,"isPrerelease":false}`, "", "view\n", "invalid semantic version"},
		{"draft", `{"tagName":"v0.6.0","isDraft":true,"isPrerelease":false}`, "", "view\n", "unpublished or prerelease"},
		{"prerelease", `{"tagName":"v0.6.0-rc.1","isDraft":false,"isPrerelease":true}`, "", "view\n", "unpublished or prerelease"},
		{"query error", "", "fail-query", "view\n", "querying latest stable release"},
		{"checksum mismatch", "", "invalid-checksum", "view\ndownload v0.6.0\n", "checksum mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, calls := prepareReleaseFixture(t, "v0.6.0")
			if tc.metadata != "" {
				t.Setenv("AGENT_TEST_RELEASE_JSON", tc.metadata)
			}
			t.Setenv("AGENT_TEST_RELEASE_MODE", tc.flags)
			updated, err := updateExecutable(target, "v0.5.0")
			if updated || err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected rejection %q before replacing: %t, %v", tc.wantErr, updated, err)
			}
			assertFileText(t, calls, tc.wantCalls)
			assertFileText(t, target, "original executable")
		})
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
			_, calls := prepareReleaseFixture(t, "agent-init/v0.5.0")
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
				assertFileText(t, calls, "view\n")
			} else if _, err := os.Stat(calls); !os.IsNotExist(err) {
				t.Fatalf("upgrade should skip GitHub, got %v", err)
			}
		})
	}
}

func prepareReleaseFixture(t *testing.T, tag string) (target, calls string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("GitHub CLI fixture uses a POSIX shell")
	}
	asset, err := releaseAssetName()
	if err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "gh")
	target = filepath.Join(dir, "installed")
	calls = filepath.Join(dir, "calls.log")
	replacement := filepath.Join(dir, "replacement")
	digest := sha256.Sum256([]byte("replacement executable"))
	if err := os.WriteFile(replacement, []byte("replacement executable"), 0o644); err != nil {
		t.Fatal(err)
	}
	const mock = `#!/bin/sh
set -eu
test "$1" = release
case "$2" in
  view)
    printf 'view\n' >> "$AGENT_TEST_RELEASE_CALLS"
    test "$3 $4 $5 $6" = '--repo Wather17/Agents --json tagName,isDraft,isPrerelease'
    test "$AGENT_TEST_RELEASE_MODE" != fail-query || exit 17
    printf '%s\n' "$AGENT_TEST_RELEASE_JSON"
    ;;
  download)
    printf 'download %s\n' "$3" >> "$AGENT_TEST_RELEASE_CALLS"
    shift 3
    while test "$1" != --dir; do shift; done
    cp "$AGENT_TEST_RELEASE_SOURCE" "$2/$AGENT_TEST_RELEASE_ASSET"
    if test "$AGENT_TEST_RELEASE_MODE" = invalid-checksum; then
      printf 'invalid  %s\n' "$AGENT_TEST_RELEASE_ASSET" > "$2/checksums.txt"
    else
      printf '%s  %s\n' "$AGENT_TEST_RELEASE_DIGEST" "$AGENT_TEST_RELEASE_ASSET" > "$2/checksums.txt"
    fi
    ;;
  *) exit 18 ;;
esac
`
	if err := os.WriteFile(path, []byte(mock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("original executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AGENT_TEST_RELEASE_JSON", fmt.Sprintf("{\"tagName\":%q,\"isDraft\":false,\"isPrerelease\":false}", tag))
	t.Setenv("AGENT_TEST_RELEASE_MODE", "")
	t.Setenv("AGENT_TEST_RELEASE_CALLS", calls)
	t.Setenv("AGENT_TEST_RELEASE_ASSET", asset)
	t.Setenv("AGENT_TEST_RELEASE_SOURCE", replacement)
	t.Setenv("AGENT_TEST_RELEASE_DIGEST", fmt.Sprintf("%x", digest))
	return target, calls
}

func assertFileText(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("%s = %q, %v, want %q", path, data, err, want)
	}
}
