package installer

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var skippedDirectoryNames = map[string]bool{
	".git":         true,
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	".worktrees":   true,
}

// DiscoverTargets walks root up to maxDepth directory levels and returns
// sorted paths that belong to the Agents framework, skipping heavy vendor
// directories and secondary git worktrees.
func DiscoverTargets(root string, maxDepth int) ([]string, error) {
	if maxDepth < 1 {
		return nil, fmt.Errorf("depth must be at least 1 (got %d)", maxDepth)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolving discovery root: %w", err)
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return nil, fmt.Errorf("inspecting discovery root %q: %w", absRoot, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("discovery root %q is not a directory", absRoot)
	}

	var targets []string
	err = filepath.WalkDir(absRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() {
			return nil
		}

		depth := relativeDepth(absRoot, path)
		if depth > 0 {
			name := entry.Name()
			if skippedDirectoryNames[name] || (name == "worktrees" && filepath.Base(filepath.Dir(path)) == ".claude") {
				return filepath.SkipDir
			}
		}

		if isSecondaryWorktree(path) || isAgentsSourceRepository(path) {
			return filepath.SkipDir
		}

		managed, err := isManagedTarget(path)
		if err != nil {
			return err
		}
		if managed {
			targets = append(targets, path)
			return filepath.SkipDir
		}

		if depth >= maxDepth {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(targets)
	return targets, nil
}

func relativeDepth(root, path string) int {
	if root == path {
		return 0
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." {
		return 0
	}
	return len(strings.Split(filepath.ToSlash(rel), "/"))
}

func isSecondaryWorktree(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, ".git"))
	if err != nil {
		return false
	}
	return !info.IsDir()
}

func isAgentsSourceRepository(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "assets.go")); err != nil {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	firstLine, _, _ := bytes.Cut(data, []byte("\n"))
	return strings.TrimSpace(string(firstLine)) == "module github.com/Wather17/Agents"
}

func isManagedTarget(dir string) (bool, error) {
	state, exists, err := readManifest(dir)
	if exists {
		if err != nil {
			// Invalid manifest still identifies an agent-init directory; let Upgrade surface the error per target.
			return true, nil
		}
		return len(state.Agents) > 0, nil
	}
	if err != nil {
		return false, err
	}
	inferred, err := inferLegacyManifestWithOptions(dir, false)
	if err != nil {
		return false, err
	}
	return len(inferred.Agents) > 0, nil
}
