package installer

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Wather17/Agents/internal/templates"
)

func TestDiscoverTargetsRespectsDepthExclusionsAndAuthoredRepos(t *testing.T) {
	root := t.TempDir()

	// Managed v2 repo at depth 1
	managedOne := filepath.Join(root, "repo-one")
	if _, _, err := Install(Options{TargetPath: managedOne, Agent: templates.Codex}); err != nil {
		t.Fatal(err)
	}

	// Managed repo with only memory-token prompt at depth 2
	managedTwo := filepath.Join(root, "group", "repo-two")
	prompt, err := templates.Read("AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	writeUpgradeFixture(t, managedTwo, "CLAUDE.md", prompt)

	// Nested directory inside managed repo should not be discovered separately
	writeUpgradeFixture(t, filepath.Join(managedOne, "subpkg"), "AGENTS.md", prompt)

	// Too deep (depth 3 when maxDepth=2)
	tooDeep := filepath.Join(root, "a", "b", "repo-deep")
	writeUpgradeFixture(t, tooDeep, "AGENTS.md", prompt)

	// Third-party authored repo without manifest or framework tokens
	thirdParty := filepath.Join(root, "third-party")
	writeUpgradeFixture(t, thirdParty, "AGENTS.md", []byte("# Own instructions\n"))

	// Excluded directories and secondary git worktree (.git as a file)
	for _, excluded := range []string{
		filepath.Join(root, "node_modules", "pkg"),
		filepath.Join(root, "vendor", "pkg"),
		filepath.Join(root, "dist", "pkg"),
		filepath.Join(root, ".worktrees", "wt1"),
		filepath.Join(root, ".claude", "worktrees", "wt2"),
	} {
		writeUpgradeFixture(t, excluded, "AGENTS.md", prompt)
	}
	secondaryWT := filepath.Join(root, "repo-wt")
	writeUpgradeFixture(t, secondaryWT, "AGENTS.md", prompt)
	writeUpgradeFixture(t, secondaryWT, ".git", []byte("gitdir: /tmp/some/repo/.git/worktrees/wt\n"))

	// Agents source repository itself must never be discovered as a target.
	sourceRepo := filepath.Join(root, "Agents")
	writeUpgradeFixture(t, sourceRepo, "AGENTS.md", prompt)
	writeUpgradeFixture(t, sourceRepo, "assets.go", []byte("package agents\n"))
	writeUpgradeFixture(t, sourceRepo, "go.mod", []byte("module github.com/Wather17/Agents\n\ngo 1.23.0\n"))

	got, err := DiscoverTargets(root, 2)
	if err != nil {
		t.Fatalf("DiscoverTargets failed: %v", err)
	}
	want := []string{managedTwo, managedOne}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("DiscoverTargets = %v, want %v", got, want)
	}

	if _, err := DiscoverTargets(root, 0); err == nil {
		t.Fatal("expected error when depth < 1")
	}
}
