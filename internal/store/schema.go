package store

import (
	"database/sql"
	"fmt"
)

// schemaVersion is the current schema version. Bump when adding migrations.
const schemaVersion = 2

// migrations maps version numbers to the SQL that migrates from version-1 to version.
// Version 1 is the initial schema.
var migrations = map[int]string{
	1: `
CREATE TABLE IF NOT EXISTS schema_version (
    version INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS branch_state (
    branch TEXT PRIMARY KEY,
    sha    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS agent_runs (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_name TEXT NOT NULL,
    commit_sha TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'running',
    reasoning  TEXT NOT NULL DEFAULT '',
    error      TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL,
    ended_at   TEXT
);

CREATE TABLE IF NOT EXISTS proposals (
    id         TEXT PRIMARY KEY,
    run_id     INTEGER REFERENCES agent_runs(id),
    agent_name TEXT NOT NULL,
    commit_sha TEXT NOT NULL,
    reasoning  TEXT NOT NULL,
    diff       TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'pending',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_agent_runs_agent_name ON agent_runs(agent_name);
CREATE INDEX IF NOT EXISTS idx_agent_runs_status ON agent_runs(status);
CREATE INDEX IF NOT EXISTS idx_proposals_status ON proposals(status);
`,
	2: `
-- Add repo_path to branch_state with composite primary key.
CREATE TABLE branch_state_new (
    repo_path TEXT NOT NULL DEFAULT '',
    branch    TEXT NOT NULL,
    sha       TEXT NOT NULL,
    PRIMARY KEY (repo_path, branch)
);
INSERT INTO branch_state_new (repo_path, branch, sha)
    SELECT '', branch, sha FROM branch_state;
DROP TABLE branch_state;
ALTER TABLE branch_state_new RENAME TO branch_state;

-- Add repo_path to agent_runs.
ALTER TABLE agent_runs ADD COLUMN repo_path TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_agent_runs_repo_path ON agent_runs(repo_path);

-- Add repo_path to proposals.
ALTER TABLE proposals ADD COLUMN repo_path TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_proposals_repo_path ON proposals(repo_path);
`,
}

// migrate runs all pending migrations up to schemaVersion.
func migrate(db *sql.DB) error {
	// Ensure schema_version table exists (bootstrap).
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`)
	if err != nil {
		return fmt.Errorf("creating schema_version table: %w", err)
	}

	var current int
	row := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_version`)
	if err := row.Scan(&current); err != nil {
		return fmt.Errorf("reading schema version: %w", err)
	}

	if current > schemaVersion {
		return fmt.Errorf("database schema version %d is newer than supported version %d (binary downgrade?)", current, schemaVersion)
	}

	for v := current + 1; v <= schemaVersion; v++ {
		ddl, ok := migrations[v]
		if !ok {
			return fmt.Errorf("missing migration for version %d", v)
		}
		if _, err := db.Exec(ddl); err != nil {
			return fmt.Errorf("running migration %d: %w", v, err)
		}
		if _, err := db.Exec(`INSERT INTO schema_version (version) VALUES (?)`, v); err != nil {
			return fmt.Errorf("recording migration %d: %w", v, err)
		}
	}

	return nil
}
