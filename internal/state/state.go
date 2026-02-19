package state

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// DefaultStatePath is the default state file location relative to the repo root.
const DefaultStatePath = ".watcher/state.json"

// Proposal represents a pending agent proposal awaiting review.
type Proposal struct {
	AgentName string `json:"agent_name"`
	CommitSHA string `json:"commit_sha"`
	Reasoning string `json:"reasoning"`
	Diff      string `json:"diff"`
}

// State holds the persisted watcher state.
type State struct {
	// LastSHA maps branch names to the last-seen commit SHA.
	LastSHA map[string]string `json:"last_sha"`

	// PendingProposals holds proposals awaiting user review.
	PendingProposals []Proposal `json:"pending_proposals,omitempty"`
}

// Store manages loading and saving watcher state.
type Store struct {
	path string
}

// NewStore creates a new Store that persists state at the given repo root.
func NewStore(repoRoot string) *Store {
	return &Store{
		path: filepath.Join(repoRoot, DefaultStatePath),
	}
}

// Load reads state from disk. Returns a fresh state if the file doesn't exist.
func (s *Store) Load() (*State, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return &State{
				LastSHA: make(map[string]string),
			}, nil
		}
		return nil, fmt.Errorf("reading state file: %w", err)
	}

	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, fmt.Errorf("parsing state file: %w", err)
	}
	if state.LastSHA == nil {
		state.LastSHA = make(map[string]string)
	}
	return &state, nil
}

// Save writes state to disk, creating the directory if needed.
func (s *Store) Save(state *State) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating state directory: %w", err)
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("serializing state: %w", err)
	}

	if err := os.WriteFile(s.path, data, 0o644); err != nil {
		return fmt.Errorf("writing state file: %w", err)
	}
	return nil
}
