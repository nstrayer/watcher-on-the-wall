package config

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/nstrayer/watcher-on-the-wall/internal/paths"
)

// DefaultConfigPath is the default path to the watcher config file,
// relative to the repository root.
const DefaultConfigPath = ".watcher/config.yml"

// CommitPolicy controls whether an agent can commit changes.
type CommitPolicy string

const (
	CommitPolicyFalse  CommitPolicy = "false"
	CommitPolicyPrompt CommitPolicy = "prompt"
	CommitPolicyTrue   CommitPolicy = "true"
)

// ThrottleStrategy controls how an agent handles rapid successive commits.
type ThrottleStrategy string

const (
	ThrottleDebounce    ThrottleStrategy = "debounce"
	ThrottleEveryCommit ThrottleStrategy = "every-commit"
)

// Throttle configures how an agent handles rapid successive commits.
type Throttle struct {
	Strategy ThrottleStrategy `yaml:"strategy"`
	Wait     time.Duration    `yaml:"wait"`
}

// UnmarshalYAML implements custom unmarshalling for Throttle to support both
// a simple string value ("debounce") and the full struct form.
func (t *Throttle) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		t.Strategy = ThrottleStrategy(value.Value)
		return nil
	}

	// Full struct form
	type raw struct {
		Strategy ThrottleStrategy `yaml:"strategy"`
		Wait     string           `yaml:"wait"`
	}
	var r raw
	if err := value.Decode(&r); err != nil {
		return err
	}
	t.Strategy = r.Strategy
	if r.Wait != "" {
		d, err := time.ParseDuration(r.Wait)
		if err != nil {
			return fmt.Errorf("invalid throttle wait duration %q: %w", r.Wait, err)
		}
		t.Wait = d
	}
	return nil
}

// Agent defines a single watcher agent configuration.
type Agent struct {
	Name       string       `yaml:"name"`
	Prompt     string       `yaml:"prompt"`
	ScanPrompt string       `yaml:"scan_prompt"`
	Backend    string       `yaml:"backend"`
	CanEdit    []string     `yaml:"can_edit"`
	CanCommit  CommitPolicy `yaml:"can_commit"`
	Throttle   Throttle     `yaml:"throttle"`
	Enabled    *bool        `yaml:"enabled,omitempty"` // nil = enabled (default); false = disabled in per-repo override
}

// Config is the top-level watcher configuration.
type Config struct {
	Agents []Agent `yaml:"agents"`
	Bell   bool    `yaml:"bell"`
}

// Load reads and parses the watcher config from the given path.
// If path is empty, it uses DefaultConfigPath relative to repoRoot.
func Load(repoRoot, path string) (*Config, error) {
	if path == "" {
		path = filepath.Join(repoRoot, DefaultConfigPath)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config file: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	return &cfg, nil
}

// Validate checks that the config is well-formed.
func (c *Config) Validate() error {
	if len(c.Agents) == 0 {
		return fmt.Errorf("no agents defined")
	}

	names := make(map[string]bool)
	for i, a := range c.Agents {
		if a.Name == "" {
			return fmt.Errorf("agent %d: name is required", i)
		}
		if names[a.Name] {
			return fmt.Errorf("agent %d: duplicate name %q", i, a.Name)
		}
		names[a.Name] = true

		if a.Prompt == "" {
			return fmt.Errorf("agent %q: prompt is required", a.Name)
		}
		if a.Backend == "" {
			return fmt.Errorf("agent %q: backend is required", a.Name)
		}
		switch a.CanCommit {
		case CommitPolicyFalse, CommitPolicyPrompt, CommitPolicyTrue:
			// valid
		default:
			return fmt.Errorf("agent %q: invalid can_commit value %q (must be false, prompt, or true)", a.Name, a.CanCommit)
		}

		switch a.Throttle.Strategy {
		case "", ThrottleDebounce, ThrottleEveryCommit:
			// valid (empty defaults to debounce)
		default:
			return fmt.Errorf("agent %q: invalid throttle strategy %q", a.Name, a.Throttle.Strategy)
		}

		// Apply defaults
		if c.Agents[i].Throttle.Strategy == "" {
			c.Agents[i].Throttle.Strategy = ThrottleDebounce
		}
		if c.Agents[i].Throttle.Wait == 0 {
			c.Agents[i].Throttle.Wait = 30 * time.Second
		}
	}

	return nil
}

// LoadGlobal loads the global config from ~/.config/watcher/config.yml.
func LoadGlobal() (*Config, error) {
	cfgPath, err := paths.ConfigPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(cfgPath)
	if os.IsNotExist(err) {
		return nil, fmt.Errorf("global config not found at %s; run 'watcher init' first", cfgPath)
	}
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("invalid global config: %w", err)
	}
	return &cfg, nil
}

// LoadRepoOverride loads a per-repo override config if it exists.
// Returns nil, nil if no override file exists.
func LoadRepoOverride(repoRoot string) (*Config, error) {
	cfgPath := filepath.Join(repoRoot, DefaultConfigPath)
	data, err := os.ReadFile(cfgPath)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("invalid repo config at %s: %w", cfgPath, err)
	}
	return &cfg, nil
}

// MergeConfigs merges a global config with an optional per-repo override.
// Per-repo agents with the same name replace global agents.
// Per-repo agents with new names are added.
// Agents with Enabled explicitly set to false are removed.
func MergeConfigs(global *Config, override *Config) *Config {
	if override == nil {
		return global
	}

	// Build a map of global agents by name, preserving order.
	agentMap := make(map[string]Agent, len(global.Agents))
	var order []string
	for _, a := range global.Agents {
		agentMap[a.Name] = a
		order = append(order, a.Name)
	}

	// Apply overrides.
	for _, a := range override.Agents {
		if a.Enabled != nil && !*a.Enabled {
			delete(agentMap, a.Name)
			continue
		}
		if _, exists := agentMap[a.Name]; !exists {
			order = append(order, a.Name)
		}
		agentMap[a.Name] = a
	}

	// Rebuild agent slice in stable order.
	var agents []Agent
	for _, name := range order {
		if a, ok := agentMap[name]; ok {
			agents = append(agents, a)
		}
	}

	merged := &Config{
		Agents: agents,
		Bell:   global.Bell || override.Bell,
	}
	return merged
}

// LoadMerged loads the global config, optionally merges with a per-repo
// override, validates, and returns the result.
func LoadMerged(repoRoot string) (*Config, error) {
	global, err := LoadGlobal()
	if err != nil {
		return nil, err
	}
	override, err := LoadRepoOverride(repoRoot)
	if err != nil {
		return nil, err
	}
	merged := MergeConfigs(global, override)
	if err := merged.Validate(); err != nil {
		return nil, fmt.Errorf("merged config for %s: %w", repoRoot, err)
	}
	return merged, nil
}
