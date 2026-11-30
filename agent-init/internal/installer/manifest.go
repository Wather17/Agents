package installer

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/Wather17/Agents/agent-init/internal/templates"
)

const (
	manifestFilename = ".agent-init.json"
	manifestVersion  = 1
)

type manifest struct {
	Version int               `json:"version"`
	Agents  []templates.Agent `json:"agents"`
}

func readManifest(targetPath string) (manifest, bool, error) {
	path := filepath.Join(targetPath, manifestFilename)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return manifest{Version: manifestVersion}, false, nil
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
	if value.Version != manifestVersion {
		return fmt.Errorf("unsupported %s version %d (expected %d)", manifestFilename, value.Version, manifestVersion)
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

func writeManifest(targetPath string, value manifest) error {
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
	value := manifest{Version: manifestVersion}
	legacyPrompts := []struct {
		path       string
		agent      templates.Agent
		v030Digest string
	}{
		{"GEMINI.md", templates.Antigravity, "379c34d361acfa0eb5e8db014d5d4c869d1c2c9d88e7c173c7293b2d7323c84a"},
		{"AGENTS.md", templates.OpenCode, "da3a61c5458cfc4b9c405409375129e3a819a237a33ec81cf0f48161ba2b1dae"},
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
		current, err := templates.Read("files/" + candidate.path)
		if err != nil {
			return manifest{}, fmt.Errorf("reading embedded agent prompt %q: %w", candidate.path, err)
		}

		normalized := bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
		if bytes.Equal(normalized, current) || matchesLegacyPrompt(normalized, candidate.v030Digest) {
			addManifestAgent(&value, candidate.agent)
		} else {
			fmt.Fprintf(os.Stderr, "warning: skipping %s: no matching Agents template or installed-agent manifest\n", path)
		}
	}
	return value, nil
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
