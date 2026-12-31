// Package installer handles the installation of agent configuration files.
package installer

import (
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
	DryRun        bool
}

// Result describes a file handled during installation.
type Result struct {
	Path       string
	Ignored    bool
	BackupPath string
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
		file   templates.File
		result Result
		update preparedFile
		mode   os.FileMode
		digest string
	}
	pending := make([]pendingFile, 0, len(files))
	installed = make([]Result, 0, len(files))
	skipped = make([]Result, 0, len(files))
	hashChanged := false

	for _, file := range files {
		content, err := templates.Read(file.SourcePath)
		if err != nil {
			return installed, skipped, fmt.Errorf("reading embedded file %q: %w", file.SourcePath, err)
		}

		target := filepath.Join(opts.TargetPath, file.TargetPath)
		result := Result{Path: target, Ignored: file.Ignored}
		update, err := prepareFile(target, content, file.Prompt)
		if err != nil {
			return installed, skipped, fmt.Errorf("checking file %q: %w", target, err)
		}
		if update.identical {
			if file.Shared && setTemplateHash(&state, file.TargetPath, sha256Digest(content)) {
				hashChanged = true
			}
			skipped = append(skipped, result)
			continue
		}
		if update.exists && !opts.Force {
			return installed, skipped, fmt.Errorf("file already exists with different content: %s (use --force to overwrite)", target)
		}

		mode := os.FileMode(0o644)
		if file.Executable {
			mode = 0o755
		}
		digest := ""
		if file.Shared {
			digest = sha256Digest(content)
		}
		pending = append(pending, pendingFile{file: file, result: result, update: update, mode: mode, digest: digest})
	}

	for _, file := range pending {
		target := file.result.Path
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return installed, skipped, fmt.Errorf("creating directory for %q: %w", target, err)
		}
		backup, err := file.update.write(opts.TargetPath, target, file.mode)
		if err != nil {
			return installed, skipped, fmt.Errorf("writing file %q: %w", target, err)
		}
		if file.file.Shared && setTemplateHash(&state, file.file.TargetPath, file.digest) {
			hashChanged = true
		}
		file.result.BackupPath = backup
		installed = append(installed, file.result)
	}

	if err := ensureGitignore(opts.TargetPath, opts.Agent); err != nil {
		return installed, skipped, fmt.Errorf("updating .gitignore: %w", err)
	}

	manifestChanged := upgradeManifestSchema(&state) || addManifestAgent(&state, opts.Agent) || hashChanged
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

	if !opts.DryRun {
		if err := removeLegacySkills(targetPath); err != nil {
			return installed, skipped, err
		}
	}

	seen := make(map[string]bool)
	files := make([]templates.File, 0)

	manifestChanged := upgradeManifestSchema(&state)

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
			if seen[file.TargetPath] {
				continue
			}
			if file.Shared && !opts.IncludeShared {
				autoUpdate, identicalHash, err := checkSharedUpgrade(targetPath, file, state.TemplateHashes)
				if err != nil {
					return installed, skipped, err
				}
				if !autoUpdate {
					if identicalHash != "" && setTemplateHash(&state, file.TargetPath, identicalHash) {
						manifestChanged = true
					}
					continue
				}
			}
			seen[file.TargetPath] = true
			files = append(files, file)
		}

		if !opts.DryRun {
			if err := ensureGitignore(targetPath, agent); err != nil {
				return installed, skipped, fmt.Errorf("updating .gitignore: %w", err)
			}
		}
	}

	for _, file := range files {
		target := filepath.Join(targetPath, file.TargetPath)
		content, err := templates.Read(file.SourcePath)
		if err != nil {
			return installed, skipped, fmt.Errorf("reading embedded file %q: %w", file.SourcePath, err)
		}

		update, err := prepareFile(target, content, file.Prompt)
		if err != nil {
			return installed, skipped, fmt.Errorf("checking file %q: %w", target, err)
		}
		if !update.exists && file.Prompt {
			// The prompt may have been removed after agent detection.
			continue
		}
		if update.identical {
			if file.Shared && setTemplateHash(&state, file.TargetPath, sha256Digest(content)) {
				manifestChanged = true
			}
			skipped = append(skipped, Result{Path: target, Ignored: file.Ignored})
			continue
		}

		mode := os.FileMode(0o644)
		if file.Executable {
			mode = 0o755
		}
		if !opts.DryRun {
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return installed, skipped, fmt.Errorf("creating directory for %q: %w", target, err)
			}
			backup, err := update.write(targetPath, target, mode)
			if err != nil {
				return installed, skipped, fmt.Errorf("writing file %q: %w", target, err)
			}
			if file.Shared && setTemplateHash(&state, file.TargetPath, sha256Digest(content)) {
				manifestChanged = true
			}
			installed = append(installed, Result{Path: target, Ignored: file.Ignored, BackupPath: backup})
		} else {
			installed = append(installed, Result{Path: target, Ignored: file.Ignored})
		}
	}

	if !opts.DryRun && (!manifestExists || manifestChanged) {
		if err := writeManifest(targetPath, state); err != nil {
			return installed, skipped, err
		}
	}

	return installed, skipped, nil
}

// checkSharedUpgrade decides whether a shared file should be auto-updated
// without --force-shared. When the file on disk already matches the embedded
// template, it returns autoUpdate=false together with the template digest so
// callers can record the hash in manifest v2 without touching or staging the
// shared file itself.
func checkSharedUpgrade(targetPath string, file templates.File, hashes map[string]string) (autoUpdate bool, identicalHash string, err error) {
	embedded, err := templates.Read(file.SourcePath)
	if err != nil {
		return false, "", fmt.Errorf("reading embedded file %q: %w", file.SourcePath, err)
	}
	embeddedDigest := sha256Digest(embedded)

	recorded, hasRecorded := hashes[file.TargetPath]
	target := filepath.Join(targetPath, file.TargetPath)
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		if !hasRecorded || recorded == "" {
			return false, "", nil
		}
		return true, "", nil
	}
	if err != nil {
		return false, "", fmt.Errorf("reading shared file %q: %w", target, err)
	}

	diskDigest := sha256Digest(data)
	if diskDigest == embeddedDigest {
		return false, embeddedDigest, nil
	}
	if !hasRecorded || recorded == "" {
		return false, "", nil
	}
	if diskDigest != recorded {
		fmt.Fprintf(os.Stderr, "warning: skipping %s: locally modified (use --force-shared to overwrite)\n", target)
		return false, "", nil
	}
	return true, "", nil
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

// LegacyPaths returns the absolute paths of legacy files removed during
// upgrade so callers can stage tracked deletions when committing.
func LegacyPaths(targetPath string) []string {
	paths := make([]string, 0, len(legacyTargets))
	for _, relativePath := range legacyTargets {
		paths = append(paths, filepath.Join(targetPath, relativePath))
	}
	return paths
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

func ensureGitignore(targetPath string, agent templates.Agent) error {
	entries, err := templates.IgnoredEntries(agent)
	if err != nil {
		return err
	}
	legacyEntries, err := templates.LegacyIgnoredEntries(agent)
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

	lineEnding := "\n"
	if strings.Contains(existing, "\r\n") {
		lineEnding = "\r\n"
	}

	cleaned, removed := removeGitignoreEntries(existing, legacyEntries, lineEnding)
	missing := filterMissing(entries, cleaned)
	if !removed && len(missing) == 0 {
		return nil
	}

	if !removed {
		f, err := os.OpenFile(gitignorePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()

		if cleaned != "" && !endsWithNewline(cleaned) {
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

	var b strings.Builder
	b.WriteString(cleaned)
	if len(missing) > 0 {
		if cleaned != "" && !endsWithNewline(cleaned) {
			b.WriteString(lineEnding)
		}
		for _, entry := range missing {
			b.WriteString(entry + lineEnding)
		}
	}

	return os.WriteFile(gitignorePath, []byte(b.String()), 0o644)
}

func removeGitignoreEntries(existing string, legacyEntries []string, lineEnding string) (string, bool) {
	if existing == "" || len(legacyEntries) == 0 {
		return existing, false
	}

	legacy := make(map[string]bool, len(legacyEntries))
	for _, entry := range legacyEntries {
		legacy[entry] = true
	}

	rawLines := strings.Split(existing, "\n")
	hadTrailingNewline := endsWithNewline(existing)
	if hadTrailingNewline {
		rawLines = rawLines[:len(rawLines)-1]
	}

	kept := make([]string, 0, len(rawLines))
	removed := false
	for _, raw := range rawLines {
		line := strings.TrimSuffix(raw, "\r")
		if legacy[line] {
			removed = true
			continue
		}
		// Collapse consecutive blank lines created by removing a legacy block.
		if removed && line == "" && (len(kept) == 0 || kept[len(kept)-1] == "") {
			continue
		}
		kept = append(kept, line)
	}
	if !removed {
		return existing, false
	}
	for len(kept) > 0 && kept[len(kept)-1] == "" {
		kept = kept[:len(kept)-1]
	}
	if len(kept) == 0 {
		return "", true
	}
	out := strings.Join(kept, lineEnding)
	if hadTrailingNewline {
		out += lineEnding
	}
	return out, true
}

func filterMissing(entries []string, existing string) []string {
	var missing []string
	for _, entry := range entries {
		if entry == "" {
			continue
		}
		if entry == "# AI agent backups" && (containsLine(existing, "/.agent-init-backups/") || containsLine(existing, ".agent-init-backups/")) {
			continue
		}
		if entry == "# Synced GitHub issues" && (containsLine(existing, "/issues/") || containsLine(existing, "issues/")) {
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
