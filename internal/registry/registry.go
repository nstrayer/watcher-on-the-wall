package registry

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/nstrayer/watcher-on-the-wall/internal/paths"
)

// RepoEntry represents a single registered repository.
type RepoEntry struct {
	Path    string `yaml:"path"`
	Enabled bool   `yaml:"enabled"`
}

// Registry tracks all repositories watched by the daemon.
type Registry struct {
	Repos []RepoEntry `yaml:"repos"`
}

// Load reads the registry from disk. Returns an empty registry if the file
// does not exist.
func Load() (*Registry, error) {
	path, err := paths.RegistryPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &Registry{}, nil
	}
	if err != nil {
		return nil, err
	}
	var reg Registry
	if err := yaml.Unmarshal(data, &reg); err != nil {
		return nil, fmt.Errorf("invalid registry: %w", err)
	}
	return &reg, nil
}

// Save writes the registry to disk atomically (temp file + rename),
// creating the directory if needed.
func (r *Registry) Save() error {
	path, err := paths.RegistryPath()
	if err != nil {
		return err
	}
	if _, err := paths.EnsureDir(); err != nil {
		return err
	}
	data, err := yaml.Marshal(r)
	if err != nil {
		return err
	}

	// Write to a temp file in the same directory, then rename for atomicity.
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".registry-*.yml")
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
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("renaming temp file: %w", err)
	}
	return nil
}

// Add registers a repo path. Returns false if already registered.
// The path is cleaned and made absolute before storing.
func (r *Registry) Add(repoPath string) (bool, error) {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return false, err
	}
	for _, entry := range r.Repos {
		if entry.Path == abs {
			return false, nil
		}
	}
	r.Repos = append(r.Repos, RepoEntry{Path: abs, Enabled: true})
	return true, nil
}

// Remove unregisters a repo path. Returns (false, nil) if not found.
func (r *Registry) Remove(repoPath string) (bool, error) {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return false, fmt.Errorf("resolving path: %w", err)
	}
	for i, entry := range r.Repos {
		if entry.Path == abs {
			r.Repos = append(r.Repos[:i], r.Repos[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

// EnabledRepos returns only repos with Enabled set to true.
func (r *Registry) EnabledRepos() []RepoEntry {
	var out []RepoEntry
	for _, e := range r.Repos {
		if e.Enabled {
			out = append(out, e)
		}
	}
	return out
}

// Contains checks if a repo path is registered (regardless of enabled state).
func (r *Registry) Contains(repoPath string) (bool, error) {
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return false, fmt.Errorf("resolving path: %w", err)
	}
	for _, entry := range r.Repos {
		if entry.Path == abs {
			return true, nil
		}
	}
	return false, nil
}
