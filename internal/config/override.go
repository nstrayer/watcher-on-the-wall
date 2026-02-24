package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// SaveRepoOverride writes a per-repo override config atomically.
// It skips Validate since overrides are intentionally incomplete.
func SaveRepoOverride(repoRoot string, cfg *Config) error {
	dir := filepath.Join(repoRoot, ".watcher")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating .watcher directory: %w", err)
	}

	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshalling config: %w", err)
	}

	cfgPath := filepath.Join(repoRoot, DefaultConfigPath)

	// Atomic write: temp file + rename.
	tmp, err := os.CreateTemp(dir, ".config-*.yml")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	tmpPath := tmp.Name()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return fmt.Errorf("writing temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, cfgPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("renaming temp file: %w", err)
	}
	return nil
}

// ToggleAgentInOverride enables or disables an agent in the per-repo override.
//   - Enabling a global agent: remove its "enabled: false" entry from override
//   - Disabling a global agent: add/update an "enabled: false" entry
//   - Toggling a custom (non-global) agent: flip its Enabled field
func ToggleAgentInOverride(repoRoot, agentName string, currentlyEnabled, isGlobal bool) error {
	override, err := LoadRepoOverride(repoRoot)
	if err != nil {
		return err
	}
	if override == nil {
		override = &Config{}
	}

	if isGlobal {
		if currentlyEnabled {
			// Disable: add/update an enabled:false entry.
			found := false
			for i, a := range override.Agents {
				if a.Name == agentName {
					f := false
					override.Agents[i].Enabled = &f
					found = true
					break
				}
			}
			if !found {
				f := false
				override.Agents = append(override.Agents, Agent{
					Name:    agentName,
					Enabled: &f,
				})
			}
		} else {
			// Enable: remove the disabled entry so the global agent takes effect.
			var filtered []Agent
			for _, a := range override.Agents {
				if a.Name == agentName {
					continue
				}
				filtered = append(filtered, a)
			}
			override.Agents = filtered
		}
	} else {
		// Custom (non-global) agent: flip Enabled field.
		for i, a := range override.Agents {
			if a.Name == agentName {
				if currentlyEnabled {
					f := false
					override.Agents[i].Enabled = &f
				} else {
					override.Agents[i].Enabled = nil // nil = enabled
				}
				break
			}
		}
	}

	return SaveRepoOverride(repoRoot, override)
}

// AddAgentToOverride adds or re-enables a global agent in a per-repo override.
// If the agent already exists and is disabled, it is re-enabled (entry removed
// so the global definition takes effect). If already enabled, this is a no-op.
func AddAgentToOverride(repoRoot string, agent Agent) error {
	override, err := LoadRepoOverride(repoRoot)
	if err != nil {
		return err
	}
	if override == nil {
		override = &Config{}
	}

	for i, a := range override.Agents {
		if a.Name == agent.Name {
			if a.Enabled != nil && !*a.Enabled {
				// Re-enable: remove the disabled entry so global takes effect.
				override.Agents = append(override.Agents[:i], override.Agents[i+1:]...)
				return SaveRepoOverride(repoRoot, override)
			}
			return nil // already enabled
		}
	}

	// Clear the enabled field -- adding means enabling.
	agent.Enabled = nil
	override.Agents = append(override.Agents, agent)
	return SaveRepoOverride(repoRoot, override)
}

// RemoveAgentFromOverride removes a custom agent from the per-repo override.
// Returns an error if the agent is global (those can only be disabled, not removed).
func RemoveAgentFromOverride(repoRoot, agentName string, isGlobal bool) error {
	if isGlobal {
		return fmt.Errorf("cannot remove global agent %q; use toggle to disable it instead", agentName)
	}

	override, err := LoadRepoOverride(repoRoot)
	if err != nil {
		return err
	}
	if override == nil {
		return nil // nothing to remove
	}

	var filtered []Agent
	for _, a := range override.Agents {
		if a.Name == agentName {
			continue
		}
		filtered = append(filtered, a)
	}
	override.Agents = filtered
	return SaveRepoOverride(repoRoot, override)
}
