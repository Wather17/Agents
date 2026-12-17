// Package agents provides embedded repository templates and skills for agent-init.
package agents

import "embed"

// Assets exposes the single-source prompt, skills, and issue sync script from the repository root.
//
//go:embed AGENTS.md scripts/sync-issues.sh all:.agents/skills
var Assets embed.FS
