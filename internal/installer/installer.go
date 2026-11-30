// Package installer handles the installation of agent configuration files.
package installer

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Wather17/Agents/internal/templates"
)

// Options controls how files are installed.
type Options struct {
	TargetPath string
	Agent      templates.Agent
	Force      bool
}

// UpgradeOptions controls which additional files are eligible for upgrade.
type UpgradeOptions struct {
	IncludeShared bool
}

// Result describes a file handled during installation.
type Result struct {
	Path    string
	Ignored bool
}

// Install writes the embedded template files to the target directory.
// It returns the files that were installed, the files that were skipped
// because they already exist with identical content, and any error.
func Install(opts Options) (installed []Result, skipped []Result, err error) {
	files, err := templates.FilesFor(opts.Agent)
	if err != nil {
		return nil, nil, err
	}
	state, manifestExists, err := readManifest(opts.TargetPath)
	if err != nil {
		return nil, nil, err
	}

	type pendingFile struct {
		result  Result
		content []byte
		mode    os.FileMode
	}
	pending := make([]pendingFile, 0, len(files))
	installed = make([]Result, 0, len(files))
	skipped = make([]Result, 0, len(files))

	for _, file := range files {
		content, err := templates.Read(file.SourcePath)
		if err != nil {
			return installed, skipped, fmt.Errorf("reading embedded file %q: %w", file.SourcePath, err)
		}

		target := filepath.Join(opts.TargetPath, file.TargetPath)
		result := Result{Path: target, Ignored: file.Ignored}
		exists, identical, err := compareFile(target, content)
		if err != nil {
			return installed, skipped, fmt.Errorf("checking file %q: %w", target, err)
		}
		if exists && identical {
			skipped = append(skipped, result)
			continue
		}
		if exists && !opts.Force {
			return installed, skipped, fmt.Errorf("file already exists with different content: %s (use --force to overwrite)", target)
		}

		mode := os.FileMode(0o644)
		if file.Executable {
			mode = 0o755
		}
		pending = append(pending, pendingFile{result: result, content: content, mode: mode})
	}

	for _, file := range pending {
		target := file.result.Path
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return installed, skipped, fmt.Errorf("creating directory for %q: %w", target, err)
		}
		if err := os.WriteFile(target, file.content, file.mode); err != nil {
			return installed, skipped, fmt.Errorf("writing file %q: %w", target, err)
		}
		installed = append(installed, file.result)
	}

	if err := ensureGitignore(opts.TargetPath, opts.Agent); err != nil {
		return installed, skipped, fmt.Errorf("updating .gitignore: %w", err)
	}

	manifestChanged := addManifestAgent(&state, opts.Agent)
	if !manifestExists || manifestChanged {
		if err := writeManifest(opts.TargetPath, state); err != nil {
			return installed, skipped, err
		}
	}

	index, created, err := bootstrapDocs(opts.TargetPath)
	if err != nil {
		return installed, skipped, fmt.Errorf("initializing project documentation: %w", err)
	}
	if created {
		installed = append(installed, Result{Path: index})
	}

	return installed, skipped, nil
}

// Upgrade updates already-installed agent prompt files and completes missing
// auxiliary files in the target directory. It does not install a new agent
// prompt or overwrite shared files such as scripts/sync-issues.sh. An agent is
// considered installed when its primary prompt file exists. It returns the
// files that were installed or updated and the files that were skipped because
// they already match the latest template.
func Upgrade(targetPath string) (installed []Result, skipped []Result, err error) {
	return UpgradeWithOptions(targetPath, UpgradeOptions{})
}

// UpgradeWithOptions behaves like Upgrade and can optionally include shared
// files in the update. Shared files are still processed at most once even when
// multiple agents are installed in the target directory.
func UpgradeWithOptions(targetPath string, opts UpgradeOptions) (installed []Result, skipped []Result, err error) {
	installed = make([]Result, 0)
	skipped = make([]Result, 0)
	state, manifestExists, err := readManifest(targetPath)
	if err != nil {
		return installed, skipped, err
	}
	if !manifestExists {
		state, err = inferLegacyManifest(targetPath)
		if err != nil {
			return installed, skipped, err
		}
	}
	if len(state.Agents) == 0 {
		return installed, skipped, nil
	}

	if err := removeLegacySkills(targetPath); err != nil {
		return installed, skipped, err
	}

	seen := make(map[string]bool)
	files := make([]templates.File, 0)

	for _, agent := range state.Agents {
		agentFiles, err := templates.FilesFor(agent)
		if err != nil {
			return installed, skipped, err
		}

		installedAgent := false
		for _, file := range agentFiles {
			if !file.Prompt {
				continue
			}

			exists, err := fileExists(filepath.Join(targetPath, file.TargetPath))
			if err != nil {
				return installed, skipped, fmt.Errorf("checking agent prompt %q: %w", file.TargetPath, err)
			}
			installedAgent = exists
			break
		}
		if !installedAgent {
			continue
		}

		for _, file := range agentFiles {
			// Manage ignored agent files and, when explicitly requested, the
			// shared synchronizer. Never process the same file twice across agents.
			shared := opts.IncludeShared && file.TargetPath == sharedSyncIssuesPath
			if (!file.Ignored && !shared) || seen[file.TargetPath] {
				continue
			}
			seen[file.TargetPath] = true
			files = append(files, file)
		}

		if err := ensureGitignore(targetPath, agent); err != nil {
			return installed, skipped, fmt.Errorf("updating .gitignore: %w", err)
		}
	}

	for _, file := range files {
		target := filepath.Join(targetPath, file.TargetPath)
		exists, err := fileExists(target)
		if err != nil {
			return installed, skipped, fmt.Errorf("checking file %q: %w", target, err)
		}
		if !exists {
			if file.Prompt {
				// The prompt existed during agent detection. Do not create it if
				// it was removed while the upgrade was running.
				continue
			}
		}

		content, err := templates.Read(file.SourcePath)
		if err != nil {
			return installed, skipped, fmt.Errorf("reading embedded file %q: %w", file.SourcePath, err)
		}

		exists, identical, err := compareFile(target, content)
		if err != nil {
			return installed, skipped, fmt.Errorf("comparing file %q: %w", target, err)
		}
		if exists && identical {
			skipped = append(skipped, Result{Path: target, Ignored: file.Ignored})
			continue
		}

		mode := os.FileMode(0o644)
		if file.Executable {
			mode = 0o755
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return installed, skipped, fmt.Errorf("creating directory for %q: %w", target, err)
		}
		if err := os.WriteFile(target, content, mode); err != nil {
			return installed, skipped, fmt.Errorf("writing file %q: %w", target, err)
		}
		installed = append(installed, Result{Path: target, Ignored: file.Ignored})
	}

	if !manifestExists {
		if err := writeManifest(targetPath, state); err != nil {
			return installed, skipped, err
		}
	}

	return installed, skipped, nil
}

func fileExists(path string) (bool, error) {
	_, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

const sharedSyncIssuesPath = "scripts/sync-issues.sh"

// legacyTargets are paths written by agent-init v0.2.0 and earlier. Skills
// now use the <name>/SKILL.md layout, the audit skill replaced the standalone
// agent file, and the opencode template installs under .opencode/skill/.
var legacyTargets = []string{
	".agents/skills/refine-issues.md",
	".agents/skills/autonomous-batch.md",
	"agents/issue-architect.md",
	".opencode/agent/issue-architect.md",
}

func removeLegacySkills(targetPath string) error {
	legacyParents := make(map[string]bool)

	for _, relativePath := range legacyTargets {
		legacyParents[filepath.Dir(filepath.Join(targetPath, relativePath))] = true

		target := filepath.Join(targetPath, relativePath)
		exists, err := fileExists(target)
		if err != nil {
			return fmt.Errorf("checking legacy skill %q: %w", target, err)
		}
		if !exists {
			continue
		}
		if err := os.Remove(target); err != nil {
			return fmt.Errorf("removing legacy skill %q: %w", target, err)
		}
		fmt.Printf("Removed legacy skill file: %s\n", target)
	}

	for parent := range legacyParents {
		if err := os.Remove(parent); err == nil {
			fmt.Printf("Removed empty legacy directory: %s\n", parent)
		}
	}
	return nil
}

// compareFile checks whether the file at path exists and whether its content
// is identical to the provided content. It returns (false, false, nil) when the
// file does not exist.
func compareFile(path string, content []byte) (exists bool, identical bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, false, nil
		}
		return false, false, err
	}
	return true, bytes.Equal(data, content), nil
}

func ensureGitignore(targetPath string, agent templates.Agent) error {
	entries, err := templates.IgnoredEntries(agent)
	if err != nil {
		return err
	}

	gitignorePath := filepath.Join(targetPath, ".gitignore")

	existing := ""
	if data, err := os.ReadFile(gitignorePath); err == nil {
		existing = string(data)
	} else if !os.IsNotExist(err) {
		return err
	}

	missing := filterMissing(entries, existing)
	if len(missing) == 0 {
		return nil
	}

	f, err := os.OpenFile(gitignorePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	lineEnding := "\n"
	if strings.Contains(existing, "\r\n") {
		lineEnding = "\r\n"
	}

	if existing != "" && !endsWithNewline(existing) {
		if _, err := f.WriteString(lineEnding); err != nil {
			return err
		}
	}

	for _, entry := range missing {
		if _, err := f.WriteString(entry + lineEnding); err != nil {
			return err
		}
	}

	return nil
}

func filterMissing(entries []string, existing string) []string {
	var missing []string
	for _, entry := range entries {
		if entry == "" {
			continue
		}
		if containsLine(existing, entry) {
			continue
		}
		// Older installs used the same paths without a leading slash.
		// Preserve those rules and avoid adding a redundant entry.
		if strings.HasPrefix(entry, "/") && containsLine(existing, entry[1:]) {
			continue
		}
		missing = append(missing, entry)
	}
	return missing
}

func containsLine(text, line string) bool {
	for _, candidate := range strings.Split(text, "\n") {
		if strings.TrimSuffix(candidate, "\r") == line {
			return true
		}
	}
	return false
}

func endsWithNewline(s string) bool {
	return len(s) > 0 && s[len(s)-1] == '\n'
}
