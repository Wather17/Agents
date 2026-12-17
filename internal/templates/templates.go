// Package templates provides the embedded files used by agent-init.
package templates

import (
	"embed"
	"fmt"

	agents "github.com/Wather17/Agents"
)

//go:embed docs/README.md
var docsFS embed.FS

// Agent represents a supported AI agent configuration.
type Agent string

const (
	// Antigravity is the default agent template.
	Antigravity Agent = "antigravity"
	// Gemini is a backwards-compatible name for Antigravity.
	Gemini Agent = Antigravity
	// OpenCode is the OpenCode agent template.
	OpenCode Agent = "opencode"
	// Codex is the OpenAI Codex agent template.
	Codex Agent = "codex"
	// Claude is the Claude Code agent template.
	Claude Agent = "claude"
)

// ParseAgent normalizes a CLI agent name to its canonical identifier.
func ParseAgent(name string) (Agent, error) {
	switch Agent(name) {
	case "gemini", Antigravity:
		return Antigravity, nil
	case OpenCode:
		return OpenCode, nil
	case Codex:
		return Codex, nil
	case Claude:
		return Claude, nil
	default:
		return "", fmt.Errorf("unsupported agent: %q", name)
	}
}

// File represents a file to be installed for a given agent.
type File struct {
	SourcePath string
	TargetPath string
	Executable bool
	// Ignored indicates whether the file should be added to .gitignore and
	// excluded from the automatic commit.
	Ignored bool
	// Shared indicates a repository-owned file that upgrade leaves untouched
	// unless --force-shared is passed.
	Shared bool
	// Prompt identifies the primary prompt that signals an agent is installed.
	Prompt bool
}

var skillNames = []string{
	"audit-issues",
	"refine-issues",
	"autonomous-batch",
	"swarm-autonomous-batch",
	"project-docs",
}

func agentFiles(promptTarget, skillPrefix string) []File {
	files := make([]File, 0, len(skillNames)+2)
	files = append(files, File{
		SourcePath: "AGENTS.md",
		TargetPath: promptTarget,
		Prompt:     true,
	})
	for _, name := range skillNames {
		files = append(files, File{
			SourcePath: ".agents/skills/" + name + "/SKILL.md",
			TargetPath: skillPrefix + "/" + name + "/SKILL.md",
		})
	}
	files = append(files, File{
		SourcePath: "scripts/sync-issues.sh",
		TargetPath: "scripts/sync-issues.sh",
		Executable: true,
		Shared:     true,
	})
	return files
}

// FilesFor returns the list of files to install for the given agent.
func FilesFor(agent Agent) ([]File, error) {
	switch agent {
	case Antigravity:
		return agentFiles("GEMINI.md", ".agents/skills"), nil
	case OpenCode:
		return agentFiles("AGENTS.md", ".opencode/skill"), nil
	case Codex:
		return agentFiles("AGENTS.md", ".agents/skills"), nil
	case Claude:
		return agentFiles("CLAUDE.md", ".claude/skills"), nil
	default:
		return nil, fmt.Errorf("unsupported agent: %q", agent)
	}
}

// Read returns the content of an embedded file.
func Read(sourcePath string) ([]byte, error) {
	if sourcePath == "docs/README.md" {
		return docsFS.ReadFile(sourcePath)
	}
	return agents.Assets.ReadFile(sourcePath)
}

// IgnoredEntries returns the gitignore entries that should be added for the
// installed files.
func IgnoredEntries(agent Agent) ([]string, error) {
	if _, err := FilesFor(agent); err != nil {
		return nil, err
	}
	return []string{
		"# AI agent backups",
		"/.agent-init-backups/",
		"",
		"# Synced GitHub issues",
		"/issues/",
	}, nil
}

// LegacyIgnoredEntries returns historical gitignore entries created by earlier
// versions of agent-init for prompts, skills, and the manifest that should now
// be tracked in Git.
func LegacyIgnoredEntries(agent Agent) ([]string, error) {
	files, err := FilesFor(agent)
	if err != nil {
		return nil, err
	}
	entries := []string{
		"# AI agent configuration files",
		"/.agent-init.json",
		".agent-init.json",
	}
	for _, file := range files {
		if file.Shared {
			continue
		}
		entries = append(entries, "/"+file.TargetPath, file.TargetPath)
	}
	return entries, nil
}
