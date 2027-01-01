// agent-init installs AI agent configuration files into a project repository.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Wather17/Agents/internal/git"
	"github.com/Wather17/Agents/internal/installer"
	"github.com/Wather17/Agents/internal/templates"
)

var (
	updateCLI       = selfUpdate
	relaunchUpgrade = relaunchUpgradeCommand
)

func main() {
	cleanupOldExecutable()

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "update":
			if _, err := selfUpdate(installedVersion()); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				os.Exit(1)
			}
			return
		case "upgrade":
			if err := runUpgradeCommand(); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				os.Exit(1)
			}
			return
		case "version":
			printVersion()
			return
		}
	}

	var (
		agentFlag = flag.String("agent", "antigravity", "Agent template to install (antigravity, codex, opencode, or claude)")
		forceFlag = flag.Bool("force", false, "Overwrite existing files")
		pathFlag  = flag.String("path", ".", "Target repository path")
		noCommit  = flag.Bool("no-commit", false, "Skip creating a git commit")
	)
	flag.Parse()

	if err := runInstall(*agentFlag, *pathFlag, *forceFlag, *noCommit); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func runUpgradeCommand() error {
	var (
		pathFlag     = flag.String("path", ".", "Target repository path")
		noCommit     = flag.Bool("no-commit", false, "Skip creating a git commit")
		forceShared  = flag.Bool("force-shared", false, "Overwrite shared files such as scripts/sync-issues.sh")
		noSelfUpdate = flag.Bool("no-self-update", false, "Apply templates using the installed executable")
		recursive    bool
		depth        = flag.Int("depth", 3, "Maximum directory depth for --recursive discovery")
		dryRun       = flag.Bool("dry-run", false, "Preview upgrade changes without modifying files or committing")
	)
	flag.BoolVar(&recursive, "recursive", false, "Recursively discover and upgrade Agents-managed repositories")
	flag.BoolVar(&recursive, "r", false, "Shorthand for --recursive")
	if err := flag.CommandLine.Parse(os.Args[2:]); err != nil {
		return err
	}
	if recursive && *depth < 1 {
		return fmt.Errorf("--depth must be at least 1 (got %d)", *depth)
	}

	absPath, err := filepath.Abs(*pathFlag)
	if err != nil {
		return fmt.Errorf("resolving target path: %w", err)
	}

	version := installedVersion()
	if !*noSelfUpdate && os.Getenv(skipSelfUpdateEnv) != "1" {
		if version == "dev" {
			fmt.Println("Skipping CLI self-update for a development build.")
		} else if replaced, err := updateCLI(version); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %v; continuing with current embedded templates\n", err)
		} else if replaced {
			return relaunchUpgrade()
		}
	}

	opts := installer.UpgradeOptions{
		IncludeShared: *forceShared,
		DryRun:        *dryRun,
	}
	if *dryRun {
		fmt.Printf("Dry run: evaluating templates with agent-init %s.\n", version)
	} else {
		fmt.Printf("Applying templates with agent-init %s.\n", version)
	}

	if recursive {
		return runRecursiveUpgrade(absPath, *depth, opts, *noCommit)
	}
	return runSingleUpgrade(absPath, opts, *noCommit)
}

func runSingleUpgrade(absPath string, opts installer.UpgradeOptions, noCommit bool) error {
	installed, skipped, err := installer.UpgradeWithOptions(absPath, opts)
	if err != nil {
		return err
	}

	printUpgradeResults(installed, skipped, opts.DryRun)

	if opts.DryRun {
		return nil
	}
	if noCommit {
		fmt.Println("Skipping git commit (--no-commit).")
		return nil
	}
	if len(installed) == 0 && len(skipped) == 0 {
		return nil
	}
	return commitIfNeeded(absPath, append(installed, skipped...), installer.LegacyPaths(absPath)...)
}

func runRecursiveUpgrade(root string, maxDepth int, opts installer.UpgradeOptions, noCommit bool) error {
	targets, err := installer.DiscoverTargets(root, maxDepth)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		fmt.Printf("No Agents-managed repositories found under %s (depth %d).\n", root, maxDepth)
		return nil
	}

	var updated, upToDate, skippedRepos, errored []string
	for _, target := range targets {
		fmt.Printf("\n==> %s\n", target)
		if git.IsRepository(target) {
			dirty, err := git.IsDirty(target)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error checking git status for %s: %v\n", target, err)
				errored = append(errored, target)
				continue
			}
			if dirty {
				fmt.Printf("Skipped (dirty working tree): %s\n", target)
				skippedRepos = append(skippedRepos, target)
				continue
			}
		}

		installed, skipped, err := installer.UpgradeWithOptions(target, opts)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error upgrading %s: %v\n", target, err)
			errored = append(errored, target)
			continue
		}

		printUpgradeResults(installed, skipped, opts.DryRun)

		if !opts.DryRun {
			if noCommit {
				fmt.Println("Skipping git commit (--no-commit).")
			} else if len(installed) > 0 || len(skipped) > 0 {
				if err := commitIfNeeded(target, append(installed, skipped...), installer.LegacyPaths(target)...); err != nil {
					fmt.Fprintf(os.Stderr, "error committing %s: %v\n", target, err)
					errored = append(errored, target)
					continue
				}
			}
		}

		if len(installed) > 0 {
			updated = append(updated, target)
		} else {
			upToDate = append(upToDate, target)
		}
	}

	fmt.Printf(
		"\nSummary: %d updated, %d up-to-date, %d skipped, %d errors\n",
		len(updated), len(upToDate), len(skippedRepos), len(errored),
	)
	if len(errored) > 0 {
		return fmt.Errorf("recursive upgrade failed for %d repository(ies)", len(errored))
	}
	return nil
}

func printUpgradeResults(installed, skipped []installer.Result, dryRun bool) {
	if !dryRun {
		printResults(installed, skipped)
		return
	}
	if len(installed) > 0 {
		fmt.Println("Would install/update files:")
		for _, r := range installed {
			fmt.Printf("  - %s\n", r.Path)
		}
	}
	if len(skipped) > 0 {
		fmt.Println("Already up to date:")
		for _, r := range skipped {
			fmt.Printf("  - %s\n", r.Path)
		}
	}
}

func runInstall(agentName, targetPath string, force, skipCommit bool) error {
	absPath, err := filepath.Abs(targetPath)
	if err != nil {
		return fmt.Errorf("resolving target path: %w", err)
	}

	agent, err := templates.ParseAgent(agentName)
	if err != nil {
		return err
	}

	installed, skipped, err := installer.Install(installer.Options{
		TargetPath: absPath,
		Agent:      agent,
		Force:      force,
	})
	if err != nil {
		return err
	}

	printResults(installed, skipped)

	if skipCommit {
		fmt.Println("Skipping git commit (--no-commit).")
		return nil
	}

	return commitIfNeeded(absPath, append(installed, skipped...))
}

func printResults(installed, skipped []installer.Result) {
	if len(installed) > 0 {
		fmt.Println("Installed files:")
	}
	for _, r := range installed {
		status := ""
		if r.Ignored {
			status = " (ignored by git)"
		}
		fmt.Printf("  - %s%s\n", r.Path, status)
		if r.BackupPath != "" {
			fmt.Printf("    Backed up previous prompt to %s\n", r.BackupPath)
		}
	}

	if len(skipped) > 0 {
		fmt.Println("Skipped (already exists and identical):")
		for _, r := range skipped {
			fmt.Printf("  - %s\n", r.Path)
		}
	}
}

func commitIfNeeded(absPath string, candidates []installer.Result, extraPaths ...string) error {
	if !git.IsRepository(absPath) {
		fmt.Println("Target path is not a git repository; skipping commit.")
		return nil
	}

	paths := []string{
		filepath.Join(absPath, ".gitignore"),
		filepath.Join(absPath, ".agent-init.json"),
	}
	for _, result := range candidates {
		if !result.Ignored {
			paths = append(paths, result.Path)
		}
	}
	paths = append(paths, extraPaths...)

	var relFiles []string
	for _, path := range paths {
		rel, err := filepath.Rel(absPath, path)
		if err != nil {
			return err
		}
		// Untracked files excluded by the project's ignore rules are absent
		// from Git status, so they never reach git add.
		changed, err := git.HasChanges(absPath, []string{rel})
		if err != nil {
			return err
		}
		if changed {
			relFiles = append(relFiles, rel)
		}
	}
	if len(relFiles) == 0 {
		fmt.Println("No changes to commit.")
		return nil
	}

	msg := "chore(agent-init): update agent configuration files"
	for _, rel := range relFiles {
		if rel != ".gitignore" {
			msg = fmt.Sprintf("chore(agent-init): update %s", filepath.Base(rel))
			break
		}
	}
	if err := git.Commit(absPath, relFiles, msg); err != nil {
		return err
	}

	fmt.Println("Committed changes.")
	return nil
}
