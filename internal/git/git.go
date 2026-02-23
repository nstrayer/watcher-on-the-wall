package git

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Commit represents a parsed git commit.
type Commit struct {
	SHA       string
	Message   string
	Timestamp time.Time
}

// Repo provides git operations for a repository at the given path.
type Repo struct {
	Path string
}

// NewRepo creates a new Repo pointing at the given directory.
func NewRepo(path string) *Repo {
	return &Repo{Path: path}
}

// run executes a git command in the repo directory and returns stdout.
func (r *Repo) run(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", r.Path}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, stderr.String())
	}
	return strings.TrimSpace(stdout.String()), nil
}

// Root returns the top-level directory of the git repository.
func (r *Repo) Root() (string, error) {
	return r.run("rev-parse", "--show-toplevel")
}

// Head returns the current HEAD SHA.
func (r *Repo) Head() (string, error) {
	return r.run("rev-parse", "HEAD")
}

// Branch returns the current branch name.
func (r *Repo) Branch() (string, error) {
	return r.run("rev-parse", "--abbrev-ref", "HEAD")
}

// Diff returns the diff between two SHAs. If toSHA is empty, diffs against HEAD.
func (r *Repo) Diff(fromSHA, toSHA string) (string, error) {
	if toSHA == "" {
		toSHA = "HEAD"
	}
	return r.run("diff", fromSHA+".."+toSHA)
}

// DiffFiles returns the list of changed file paths between two SHAs.
func (r *Repo) DiffFiles(fromSHA, toSHA string) ([]string, error) {
	if toSHA == "" {
		toSHA = "HEAD"
	}
	out, err := r.run("diff", "--name-only", fromSHA+".."+toSHA)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// Log returns the last n commits starting from the given ref.
func (r *Repo) Log(ref string, n int) ([]Commit, error) {
	if ref == "" {
		ref = "HEAD"
	}
	// Use a separator that won't appear in commit messages.
	sep := "---WATCHER-SEP---"
	format := fmt.Sprintf("%%H%s%%s%s%%aI", sep, sep)
	out, err := r.run("log", fmt.Sprintf("-n%d", n), fmt.Sprintf("--format=%s", format), ref)
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}

	var commits []Commit
	for _, line := range strings.Split(out, "\n") {
		parts := strings.SplitN(line, sep, 3)
		if len(parts) != 3 {
			continue
		}
		t, err := time.Parse(time.RFC3339, parts[2])
		if err != nil {
			return nil, fmt.Errorf("parsing timestamp %q: %w", parts[2], err)
		}
		commits = append(commits, Commit{
			SHA:       parts[0],
			Message:   parts[1],
			Timestamp: t,
		})
	}
	return commits, nil
}

// Add stages the given files.
func (r *Repo) Add(files ...string) error {
	args := append([]string{"add"}, files...)
	_, err := r.run(args...)
	return err
}

// CommitChanges creates a commit with the given message.
func (r *Repo) CommitChanges(message string) (string, error) {
	_, err := r.run("commit", "-m", message)
	if err != nil {
		return "", err
	}
	return r.Head()
}
