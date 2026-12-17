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
	var pathFlag = flag.String("path", ".", "Target repository path")
	var noCommit = flag.Bool("no-commit", false, "Skip creating a git commit")
	var forceShared = flag.Bool("force-shared", false, "Overwrite shared files such as scripts/sync-issues.sh")
	noSelfUpdate := flag.Bool("no-self-update", false, "Apply templates using the installed executable")
	if err := flag.CommandLine.Parse(os.Args[2:]); err != nil {
		return err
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

	fmt.Printf("Applying templates with agent-init %s.\n", version)
	installed, skipped, err := installer.UpgradeWithOptions(absPath, installer.UpgradeOptions{
		IncludeShared: *forceShared,
	})
	if err != nil {
		return err
	}

	printResults(installed, skipped)

	if *noCommit {
		fmt.Println("Skipping git commit (--no-commit).")
		return nil
	}

	if len(installed) == 0 && len(skipped) == 0 {
		return nil
	}
	return commitIfNeeded(absPath, append(installed, skipped...))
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

func commitIfNeeded(absPath string, candidates []installer.Result) error {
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
