package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// AgentRun represents a single agent execution record.
type AgentRun struct {
	ID        int64
	RepoPath  string
	AgentName string
	CommitSHA string
	Status    string
	Reasoning string
	Error     string
	StartedAt time.Time
	EndedAt   *time.Time
}

// Proposal represents a pending or resolved proposal from an agent.
type Proposal struct {
	ID        string
	RunID     int64
	RepoPath  string
	AgentName string
	CommitSHA string
	Reasoning string
	Diff      string
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Store wraps a SQLite database for watcher persistence.
type Store struct {
	db *sql.DB
}

// Open creates or opens the SQLite database at dbPath, runs migrations,
// and enables WAL mode.
func Open(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(wal)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}

	// Run schema migrations.
	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrating database: %w", err)
	}

	return &Store{db: db}, nil
}

// Close closes the database connection.
func (s *Store) Close() error {
	return s.db.Close()
}

// --- Branch state (satisfies watcher.BranchTracker) ---

// GetBranchSHA returns the last-seen SHA for a branch in a specific repo, or "" if unknown.
func (s *Store) GetBranchSHA(ctx context.Context, repoPath, branch string) (string, error) {
	var sha string
	err := s.db.QueryRowContext(ctx,
		`SELECT sha FROM branch_state WHERE repo_path = ? AND branch = ?`,
		repoPath, branch).Scan(&sha)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("querying branch SHA: %w", err)
	}
	return sha, nil
}

// SetBranchSHA upserts the last-seen SHA for a branch in a specific repo.
func (s *Store) SetBranchSHA(ctx context.Context, repoPath, branch, sha string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO branch_state (repo_path, branch, sha) VALUES (?, ?, ?)
		 ON CONFLICT(repo_path, branch) DO UPDATE SET sha = excluded.sha`,
		repoPath, branch, sha)
	if err != nil {
		return fmt.Errorf("setting branch SHA: %w", err)
	}
	return nil
}

// DeleteBranchSHA removes a branch state row for a specific repo path.
func (s *Store) DeleteBranchSHA(ctx context.Context, repoPath, branch string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM branch_state WHERE repo_path = ? AND branch = ?`,
		repoPath, branch)
	if err != nil {
		return fmt.Errorf("deleting branch SHA: %w", err)
	}
	return nil
}

// MigrateLegacyBranchSHA atomically writes a scoped branch state row and
// deletes the legacy (repo_path='') row in a single transaction. This
// prevents races where concurrent trackers could both claim the same
// legacy row, and ensures the legacy row is only deleted after the
// scoped row is successfully written.
func (s *Store) MigrateLegacyBranchSHA(ctx context.Context, repoPath, branch, sha string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning migration tx: %w", err)
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx,
		`INSERT INTO branch_state (repo_path, branch, sha) VALUES (?, ?, ?)
		 ON CONFLICT(repo_path, branch) DO UPDATE SET sha = excluded.sha`,
		repoPath, branch, sha)
	if err != nil {
		return fmt.Errorf("setting scoped branch SHA: %w", err)
	}

	_, err = tx.ExecContext(ctx,
		`DELETE FROM branch_state WHERE repo_path = '' AND branch = ?`,
		branch)
	if err != nil {
		return fmt.Errorf("deleting legacy branch SHA: %w", err)
	}

	return tx.Commit()
}

// --- Agent runs ---

// InsertAgentRun creates a new agent run record and returns its ID.
func (s *Store) InsertAgentRun(ctx context.Context, run *AgentRun) (int64, error) {
	result, err := s.db.ExecContext(ctx,
		`INSERT INTO agent_runs (repo_path, agent_name, commit_sha, status, reasoning, error, started_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		run.RepoPath, run.AgentName, run.CommitSHA, run.Status, run.Reasoning, run.Error,
		run.StartedAt.UTC().Format(time.RFC3339))
	if err != nil {
		return 0, fmt.Errorf("inserting agent run: %w", err)
	}
	return result.LastInsertId()
}

// UpdateAgentRun updates a completed agent run.
func (s *Store) UpdateAgentRun(ctx context.Context, id int64, status, reasoning, errMsg string, endedAt time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE agent_runs SET status = ?, reasoning = ?, error = ?, ended_at = ? WHERE id = ?`,
		status, reasoning, errMsg, endedAt.UTC().Format(time.RFC3339), id)
	if err != nil {
		return fmt.Errorf("updating agent run: %w", err)
	}
	return nil
}

// ListAgentRuns returns the most recent agent runs, up to limit.
// If repoPath is non-empty, only runs for that repo are returned.
func (s *Store) ListAgentRuns(ctx context.Context, limit int, repoPath string) ([]AgentRun, error) {
	var query string
	var args []any
	if repoPath != "" {
		query = `SELECT id, repo_path, agent_name, commit_sha, status, reasoning, error, started_at, ended_at
			FROM agent_runs WHERE repo_path = ? ORDER BY id DESC LIMIT ?`
		args = []any{repoPath, limit}
	} else {
		query = `SELECT id, repo_path, agent_name, commit_sha, status, reasoning, error, started_at, ended_at
			FROM agent_runs ORDER BY id DESC LIMIT ?`
		args = []any{limit}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listing agent runs: %w", err)
	}
	defer rows.Close()

	var runs []AgentRun
	for rows.Next() {
		var r AgentRun
		var startedAt string
		var endedAt sql.NullString
		if err := rows.Scan(&r.ID, &r.RepoPath, &r.AgentName, &r.CommitSHA, &r.Status,
			&r.Reasoning, &r.Error, &startedAt, &endedAt); err != nil {
			return nil, fmt.Errorf("scanning agent run: %w", err)
		}
		t, err := time.Parse(time.RFC3339, startedAt)
		if err != nil {
			return nil, fmt.Errorf("parsing started_at for run %d: %w", r.ID, err)
		}
		r.StartedAt = t
		if endedAt.Valid {
			t, err := time.Parse(time.RFC3339, endedAt.String)
			if err != nil {
				return nil, fmt.Errorf("parsing ended_at for run %d: %w", r.ID, err)
			}
			r.EndedAt = &t
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

// --- Proposals ---

// InsertProposal creates a new proposal record.
func (s *Store) InsertProposal(ctx context.Context, p *Proposal) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO proposals (id, run_id, repo_path, agent_name, commit_sha, reasoning, diff, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.RunID, p.RepoPath, p.AgentName, p.CommitSHA, p.Reasoning, p.Diff, p.Status,
		p.CreatedAt.UTC().Format(time.RFC3339), p.UpdatedAt.UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("inserting proposal: %w", err)
	}
	return nil
}

// UpdateProposalStatus changes a proposal's status.
func (s *Store) UpdateProposalStatus(ctx context.Context, id, status string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE proposals SET status = ?, updated_at = ? WHERE id = ?`,
		status, time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return fmt.Errorf("updating proposal status: %w", err)
	}
	return nil
}

// GetProposal returns a single proposal by ID.
func (s *Store) GetProposal(ctx context.Context, id string) (*Proposal, error) {
	var p Proposal
	var createdAt, updatedAt string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, run_id, repo_path, agent_name, commit_sha, reasoning, diff, status, created_at, updated_at
		 FROM proposals WHERE id = ?`, id).
		Scan(&p.ID, &p.RunID, &p.RepoPath, &p.AgentName, &p.CommitSHA, &p.Reasoning, &p.Diff, &p.Status,
			&createdAt, &updatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("getting proposal: %w", err)
	}
	ct, err := time.Parse(time.RFC3339, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parsing created_at for proposal %s: %w", p.ID, err)
	}
	p.CreatedAt = ct
	ut, err := time.Parse(time.RFC3339, updatedAt)
	if err != nil {
		return nil, fmt.Errorf("parsing updated_at for proposal %s: %w", p.ID, err)
	}
	p.UpdatedAt = ut
	return &p, nil
}

// ListPendingProposals returns all proposals with status "pending".
func (s *Store) ListPendingProposals(ctx context.Context) ([]Proposal, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, run_id, repo_path, agent_name, commit_sha, reasoning, diff, status, created_at, updated_at
		 FROM proposals WHERE status = 'pending' ORDER BY created_at ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing pending proposals: %w", err)
	}
	defer rows.Close()

	var proposals []Proposal
	for rows.Next() {
		var p Proposal
		var createdAt, updatedAt string
		if err := rows.Scan(&p.ID, &p.RunID, &p.RepoPath, &p.AgentName, &p.CommitSHA, &p.Reasoning, &p.Diff, &p.Status,
			&createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("scanning proposal: %w", err)
		}
		t, err := time.Parse(time.RFC3339, createdAt)
		if err != nil {
			return nil, fmt.Errorf("parsing created_at for proposal %s: %w", p.ID, err)
		}
		p.CreatedAt = t
		t, err = time.Parse(time.RFC3339, updatedAt)
		if err != nil {
			return nil, fmt.Errorf("parsing updated_at for proposal %s: %w", p.ID, err)
		}
		p.UpdatedAt = t
		proposals = append(proposals, p)
	}
	return proposals, rows.Err()
}
