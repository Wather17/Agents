package templates

import (
	"slices"
	"strings"
	"testing"
)

func TestParseAgent(t *testing.T) {
	tests := map[string]Agent{
		"antigravity": Antigravity,
		"gemini":      Antigravity,
		"opencode":    OpenCode,
		"codex":       Codex,
		"claude":      Claude,
	}
	for input, expected := range tests {
		agent, err := ParseAgent(input)
		if err != nil {
			t.Fatalf("ParseAgent(%q) returned an error: %v", input, err)
		}
		if agent != expected {
			t.Errorf("ParseAgent(%q) = %q, want %q", input, agent, expected)
		}
	}
	if _, err := ParseAgent("unknown"); err == nil {
		t.Fatal("expected unsupported agent to fail")
	}
}

func TestFilesForGemini(t *testing.T) {
	files, err := FilesFor(Gemini)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(files) != 7 {
		t.Fatalf("expected 7 files, got %d", len(files))
	}

	if files[0].TargetPath != "GEMINI.md" || files[0].Ignored || files[0].Shared || !files[0].Prompt {
		t.Errorf("GEMINI.md should be tracked and managed, got %+v", files[0])
	}

	if files[1].TargetPath != ".agents/skills/audit-issues/SKILL.md" || files[1].Ignored || files[1].Shared || files[1].Prompt {
		t.Errorf("audit-issues SKILL.md should be tracked and managed, got %+v", files[1])
	}

	if files[2].TargetPath != ".agents/skills/refine-issues/SKILL.md" || files[2].Ignored || files[2].Shared || files[2].Prompt {
		t.Errorf("refine-issues SKILL.md should be tracked and managed, got %+v", files[2])
	}

	if files[3].TargetPath != ".agents/skills/autonomous-batch/SKILL.md" || files[3].Ignored || files[3].Shared || files[3].Prompt {
		t.Errorf("autonomous-batch SKILL.md should be tracked and managed, got %+v", files[3])
	}

	if files[6].TargetPath != "scripts/sync-issues.sh" || files[6].Ignored || !files[6].Shared {
		t.Errorf("sync-issues.sh should be tracked and shared, got %+v", files[6])
	}
}

func TestFilesForUnsupportedAgent(t *testing.T) {
	_, err := FilesFor("unknown")
	if err == nil {
		t.Fatal("expected error for unsupported agent")
	}

	_, err = IgnoredEntries("unknown")
	if err == nil {
		t.Fatal("expected error for unsupported agent ignored entries")
	}
}

func TestFilesForOpenCode(t *testing.T) {
	files, err := FilesFor(OpenCode)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(files) != 7 {
		t.Fatalf("expected 7 files, got %d", len(files))
	}

	if files[0].TargetPath != "AGENTS.md" || files[0].Ignored || files[0].Shared || !files[0].Prompt {
		t.Errorf("AGENTS.md should be tracked and managed, got %+v", files[0])
	}

	if files[1].TargetPath != ".opencode/skill/audit-issues/SKILL.md" || files[1].Ignored || files[1].Shared || files[1].Prompt {
		t.Errorf("audit-issues SKILL.md should be tracked and managed, got %+v", files[1])
	}

	if files[2].TargetPath != ".opencode/skill/refine-issues/SKILL.md" || files[2].Ignored || files[2].Shared || files[2].Prompt {
		t.Errorf("refine-issues SKILL.md should be tracked and managed, got %+v", files[2])
	}

	if files[3].TargetPath != ".opencode/skill/autonomous-batch/SKILL.md" || files[3].Ignored || files[3].Shared || files[3].Prompt {
		t.Errorf("autonomous-batch SKILL.md should be tracked and managed, got %+v", files[3])
	}

	if files[6].TargetPath != "scripts/sync-issues.sh" || files[6].Ignored || !files[6].Shared {
		t.Errorf("sync-issues.sh should be tracked and shared, got %+v", files[6])
	}

	entries, err := IgnoredEntries(OpenCode)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !slices.Contains(entries, "/issues/") || !slices.Contains(entries, "/.agent-init-backups/") {
		t.Errorf("expected /issues/ and /.agent-init-backups/ in ignored entries, got %v", entries)
	}
	if slices.Contains(entries, "/AGENTS.md") {
		t.Errorf("AGENTS.md should not be in ignored entries, got %v", entries)
	}
}

func TestFilesForCodexAndClaude(t *testing.T) {
	tests := []struct {
		agent       Agent
		prompt      string
		skillPrefix string
	}{
		{agent: Codex, prompt: "AGENTS.md", skillPrefix: ".agents/skills"},
		{agent: Claude, prompt: "CLAUDE.md", skillPrefix: ".claude/skills"},
	}
	for _, tt := range tests {
		files, err := FilesFor(tt.agent)
		if err != nil {
			t.Fatalf("FilesFor(%s) returned an error: %v", tt.agent, err)
		}
		if len(files) != 7 {
			t.Fatalf("FilesFor(%s) returned %d files, want 7", tt.agent, len(files))
		}
		if files[0].TargetPath != tt.prompt || !files[0].Prompt {
			t.Errorf("unexpected prompt for %s: %+v", tt.agent, files[0])
		}
		if files[1].TargetPath != tt.skillPrefix+"/audit-issues/SKILL.md" {
			t.Errorf("unexpected skill path for %s: %s", tt.agent, files[1].TargetPath)
		}
	}
}

func TestIgnoredEntriesOnlyIgnoreBackupsAndIssues(t *testing.T) {
	for _, agent := range []Agent{Gemini, OpenCode, Codex, Claude} {
		entries, err := IgnoredEntries(agent)
		if err != nil {
			t.Fatalf("unexpected error for %s: %v", agent, err)
		}
		for _, want := range []string{"/.agent-init-backups/", "/issues/"} {
			if !slices.Contains(entries, want) {
				t.Errorf("expected %q in ignored entries for %s, got %v", want, agent, entries)
			}
		}
		legacy, err := LegacyIgnoredEntries(agent)
		if err != nil {
			t.Fatalf("unexpected legacy error for %s: %v", agent, err)
		}
		for _, unignored := range legacy {
			if slices.Contains(entries, unignored) {
				t.Errorf("legacy entry %q should no longer be ignored for %s", unignored, agent)
			}
		}
	}
}

func TestReadEmbeddedFiles(t *testing.T) {
	agents := []Agent{Antigravity, OpenCode, Codex, Claude}
	for _, agent := range agents {
		files, _ := FilesFor(agent)
		for _, file := range files {
			data, err := Read(file.SourcePath)
			if err != nil {
				t.Errorf("failed to read %q: %v", file.SourcePath, err)
				continue
			}
			if len(data) == 0 {
				t.Errorf("embedded file %q is empty", file.SourcePath)
			}
		}
	}
}

func TestProjectDocsMapping(t *testing.T) {
	for agent, path := range map[Agent]string{
		Antigravity: ".agents/skills/project-docs/SKILL.md",
		Codex:       ".agents/skills/project-docs/SKILL.md",
		OpenCode:    ".opencode/skill/project-docs/SKILL.md",
		Claude:      ".claude/skills/project-docs/SKILL.md",
	} {
		files, err := FilesFor(agent)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(files, func(file File) bool {
			return file.TargetPath == path && file.SourcePath == ".agents/skills/project-docs/SKILL.md" && !file.Ignored && !file.Shared
		}) {
			t.Errorf("%s missing platform skill %s", agent, path)
		}
		legacy, err := LegacyIgnoredEntries(agent)
		if err != nil || !slices.Contains(legacy, "/"+path) {
			t.Errorf("%s missing legacy ignore entry for %s: %v", agent, path, err)
		}
	}
}

func TestRefineIssuesSkillContainsPlanModeContract(t *testing.T) {
	data, err := Read(".agents/skills/refine-issues/SKILL.md")
	if err != nil {
		t.Fatalf("failed to read refine-issues skill: %v", err)
	}

	skill := string(data)
	for _, expected := range []string{
		"## 1.1. Contrato no Modo Plan",
		"não implementar a mudança descrita nela",
		"não autoriza alterar código de produção, testes ou configuração",
		"`status:ready`, `status:needs-refinement` ou `status:blocked`",
		"somente depois de obter consenso",
		"Se o usuário mudar explicitamente o objetivo para implementação",
	} {
		if !strings.Contains(skill, expected) {
			t.Errorf("refine-issues skill missing plan-mode contract %q", expected)
		}
	}
}

func TestPromptTemplatesContainMemoryCommitAndWorktreeRules(t *testing.T) {
	data, err := Read("AGENTS.md")
	if err != nil {
		t.Fatalf("failed to read AGENTS.md: %v", err)
	}
	prompt := string(data)
	for _, expected := range []string{
		"swarm-autonomous-batch",
		"Sempre que alterar o próprio arquivo de memória",
		"faça o commit dessa alteração na branch atual",
	} {
		if !strings.Contains(prompt, expected) {
			t.Errorf("AGENTS.md missing expected rule %q", expected)
		}
	}
}

func TestPromptTemplatesContainUpstreamSyncRuleForSupportedAgents(t *testing.T) {
	for _, agent := range []Agent{Codex, OpenCode, Claude, Antigravity} {
		files, err := FilesFor(agent)
		if err != nil {
			t.Fatalf("FilesFor(%s): %v", agent, err)
		}
		var promptPath string
		for _, file := range files {
			if file.Prompt {
				promptPath = file.SourcePath
				break
			}
		}
		if promptPath == "" {
			t.Fatalf("missing prompt file for %s", agent)
		}
		data, err := Read(promptPath)
		if err != nil {
			t.Fatalf("Read(%q): %v", promptPath, err)
		}
		prompt := string(data)
		for _, expected := range []string{
			"### Sincronização inicial com o upstream",
			"git status --short --branch",
			"@{upstream}",
			"git rev-list --left-right --count HEAD...'@{upstream}'",
			"git pull --ff-only --no-rebase",
			"git rev-parse HEAD '@{upstream}'",
			"detached HEAD",
			"revisão fixa",
		} {
			if !strings.Contains(prompt, expected) {
				t.Errorf("%s prompt (%s) missing upstream sync rule %q", agent, promptPath, expected)
			}
		}
	}
}

func TestSwarmAutonomousBatchSkillContractAndMapping(t *testing.T) {
	for agent, target := range map[Agent]string{
		Antigravity: ".agents/skills/swarm-autonomous-batch/SKILL.md",
		Codex:       ".agents/skills/swarm-autonomous-batch/SKILL.md",
		OpenCode:    ".opencode/skill/swarm-autonomous-batch/SKILL.md",
		Claude:      ".claude/skills/swarm-autonomous-batch/SKILL.md",
	} {
		files, err := FilesFor(agent)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(files, func(file File) bool {
			return file.TargetPath == target && file.SourcePath == ".agents/skills/swarm-autonomous-batch/SKILL.md" && !file.Ignored && !file.Shared
		}) {
			t.Errorf("%s missing swarm-autonomous-batch mapping %s", agent, target)
		}
	}

	data, err := Read(".agents/skills/swarm-autonomous-batch/SKILL.md")
	if err != nil {
		t.Fatalf("failed to read swarm-autonomous-batch skill: %v", err)
	}
	skill := string(data)
	for _, expected := range []string{
		"name: swarm-autonomous-batch",
		"3 workers simultâneos",
		"Clusters sequenciais",
		"exclusivamente pelo Controller",
		"Antigravity",
		"Claude Code",
		"OpenAI Codex",
		"OpenCode",
	} {
		if !strings.Contains(skill, expected) {
			t.Errorf("swarm-autonomous-batch skill missing %q", expected)
		}
	}
}

func TestBootstrapCIPolicyContractAcrossAllAgents(t *testing.T) {
	// These assertions verify template/instruction contract propagation across
	// all supported agents; runtime LLM behavior is evaluated separately by
	// scenario exercises documented in issue #68.
	batchData, err := Read(".agents/skills/autonomous-batch/SKILL.md")
	if err != nil {
		t.Fatalf("failed to read autonomous-batch skill: %v", err)
	}
	batchSkill := string(batchData)
	for _, expected := range []string{
		"### Política de CI e Bootstrap",
		"`PASSED`",
		"`PENDING`",
		"`FAILED`",
		"`NOT_CONFIGURED`",
		"`NOT_APPLICABLE`",
		"`UNAVAILABLE`",
		"nunca usar `--admin`",
		"Nunca** apresente CI ausente como CI verde",
		"Primeira CI",
		"Fim do bootstrap",
		"agents:memory",
		"precedência",
	} {
		if !strings.Contains(batchSkill, expected) {
			t.Errorf("autonomous-batch skill missing bootstrap CI policy contract %q", expected)
		}
	}

	swarmData, err := Read(".agents/skills/swarm-autonomous-batch/SKILL.md")
	if err != nil {
		t.Fatalf("failed to read swarm-autonomous-batch skill: %v", err)
	}
	swarmSkill := string(swarmData)
	for _, expected := range []string{
		"Política de CI e Bootstrap",
		"único responsável",
		"`UNAVAILABLE`",
		"workers não têm permissão de integrar",
	} {
		if !strings.Contains(swarmSkill, expected) {
			t.Errorf("swarm-autonomous-batch skill missing bootstrap CI contract %q", expected)
		}
	}

	refineData, err := Read(".agents/skills/refine-issues/SKILL.md")
	if err != nil {
		t.Fatalf("failed to read refine-issues skill: %v", err)
	}
	refineSkill := string(refineData)
	for _, expected := range []string{
		"Política de CI e Bootstrap",
		"exigências explícitas desta issue prevalecem",
	} {
		if !strings.Contains(refineSkill, expected) {
			t.Errorf("refine-issues skill missing conditional CI DoD %q", expected)
		}
	}

	for _, agent := range []Agent{Antigravity, Codex, OpenCode, Claude} {
		files, err := FilesFor(agent)
		if err != nil {
			t.Fatalf("FilesFor(%s): %v", agent, err)
		}
		var promptPath string
		for _, file := range files {
			if file.Prompt {
				promptPath = file.SourcePath
				break
			}
		}
		data, err := Read(promptPath)
		if err != nil {
			t.Fatalf("Read(%q): %v", promptPath, err)
		}
		prompt := string(data)
		for _, expected := range []string{
			"Política de CI e Bootstrap",
			"`NOT_CONFIGURED`",
			"`NOT_APPLICABLE`",
			"`UNAVAILABLE`",
			"`--admin`",
		} {
			if !strings.Contains(prompt, expected) {
				t.Errorf("%s prompt (%s) missing bootstrap CI rule %q", agent, promptPath, expected)
			}
		}
	}
}
