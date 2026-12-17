package installer

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/Wather17/Agents/internal/templates"
)

const (
	manifestFilename  = ".agent-init.json"
	manifestFramework = "Wather17/Agents"
	manifestVersion   = 2
	legacyManifestV1  = 1
)

type manifest struct {
	Version        int               `json:"version"`
	Framework      string            `json:"framework,omitempty"`
	Agents         []templates.Agent `json:"agents"`
	TemplateHashes map[string]string `json:"templateHashes,omitempty"`
}

func readManifest(targetPath string) (manifest, bool, error) {
	path := filepath.Join(targetPath, manifestFilename)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return manifest{Version: manifestVersion, Framework: manifestFramework}, false, nil
		}
		return manifest{}, false, fmt.Errorf("reading agent manifest: %w", err)
	}

	var value manifest
	if err := json.Unmarshal(data, &value); err != nil {
		return manifest{}, true, fmt.Errorf("invalid %s: %w", manifestFilename, err)
	}
	if err := validateManifest(value); err != nil {
		return manifest{}, true, err
	}
	normalizeManifest(&value)
	return value, true, nil
}

func validateManifest(value manifest) error {
	if value.Version != legacyManifestV1 && value.Version != manifestVersion {
		return fmt.Errorf("unsupported %s version %d (expected %d)", manifestFilename, value.Version, manifestVersion)
	}
	if value.Version == manifestVersion && value.Framework != "" && value.Framework != manifestFramework {
		return fmt.Errorf("unsupported %s framework %q", manifestFilename, value.Framework)
	}
	for _, agent := range value.Agents {
		parsed, err := templates.ParseAgent(string(agent))
		if err != nil {
			return fmt.Errorf("invalid %s agent %q", manifestFilename, agent)
		}
		if parsed != agent {
			return fmt.Errorf("non-canonical %s agent %q", manifestFilename, agent)
		}
	}
	return nil
}

func normalizeManifest(value *manifest) {
	unique := make(map[templates.Agent]bool, len(value.Agents))
	agents := make([]templates.Agent, 0, len(value.Agents))
	for _, agent := range value.Agents {
		if unique[agent] {
			continue
		}
		unique[agent] = true
		agents = append(agents, agent)
	}
	sort.Slice(agents, func(i, j int) bool { return agents[i] < agents[j] })
	value.Agents = agents
}

func addManifestAgent(value *manifest, agent templates.Agent) bool {
	for _, existing := range value.Agents {
		if existing == agent {
			return false
		}
	}
	value.Agents = append(value.Agents, agent)
	normalizeManifest(value)
	return true
}

func setTemplateHash(value *manifest, path, digest string) bool {
	if digest == "" {
		return false
	}
	if value.TemplateHashes == nil {
		value.TemplateHashes = make(map[string]string)
	}
	if value.TemplateHashes[path] == digest {
		return false
	}
	value.TemplateHashes[path] = digest
	return true
}

func upgradeManifestSchema(value *manifest) bool {
	changed := false
	if value.Version != manifestVersion {
		value.Version = manifestVersion
		changed = true
	}
	if value.Framework != manifestFramework {
		value.Framework = manifestFramework
		changed = true
	}
	return changed
}

func sha256Digest(content []byte) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(content))
}

func writeManifest(targetPath string, value manifest) error {
	upgradeManifestSchema(&value)
	normalizeManifest(&value)
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding agent manifest: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(targetPath, manifestFilename), data, 0o644); err != nil {
		return fmt.Errorf("writing agent manifest: %w", err)
	}
	return nil
}

func inferLegacyManifest(targetPath string) (manifest, error) {
	return inferLegacyManifestWithOptions(targetPath, true)
}

func inferLegacyManifestWithOptions(targetPath string, warn bool) (manifest, error) {
	value := manifest{Version: manifestVersion, Framework: manifestFramework}
	legacyPrompts := []struct {
		path       string
		agent      templates.Agent
		v030Digest string
	}{
		{"GEMINI.md", templates.Antigravity, "379c34d361acfa0eb5e8db014d5d4c869d1c2c9d88e7c173c7293b2d7323c84a"},
		{"AGENTS.md", templates.OpenCode, "da3a61c5458cfc4b9c405409375129e3a819a237a33ec81cf0f48161ba2b1dae"},
		{"CLAUDE.md", templates.Claude, ""},
	}

	for _, candidate := range legacyPrompts {
		path := filepath.Join(targetPath, candidate.path)
		content, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return manifest{}, fmt.Errorf("reading legacy agent prompt %q: %w", path, err)
		}
		current, err := templates.Read("AGENTS.md")
		if err != nil {
			return manifest{}, fmt.Errorf("reading embedded agent prompt %q: %w", candidate.path, err)
		}

		normalized := bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
		if bytes.Equal(normalized, current) ||
			(candidate.agent != templates.Claude && matchesLegacyPrompt(normalized, candidate.v030Digest)) ||
			hasManagedMemoryToken(normalized) {
			addManifestAgent(&value, candidate.agent)
		} else if warn {
			fmt.Fprintf(os.Stderr, "warning: skipping %s: no matching Agents template or installed-agent manifest\n", path)
		}
	}
	return value, nil
}

func hasManagedMemoryToken(content []byte) bool {
	block, err := findMemoryBlock(content)
	return err == nil && block.start != -1
}

// v0.3.0 used distinct prompts for Antigravity and OpenCode. The other
// historical releases below shipped an identical prompt for both paths.
func matchesLegacyPrompt(content []byte, v030Digest string) bool {
	switch fmt.Sprintf("%x", sha256.Sum256(content)) {
	case "fee205870c0b54d1304afb2e4c3f763e3e27e98facc5068d0b79d1c38b62b13e", // v0.1.0
		"6ed100fc7d010f5662c077e0f19db260ca047a721a502a50ed678e18c0ccdd07", // v0.2.0
		v030Digest,
		"e004b48e3a545faf98d8e0e2dbbf2af4c8e19bd140faff16dcc4b2698d51480a": // v0.4.0 and v0.5.0
		return true
	}
	return false
}
