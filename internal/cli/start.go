package cli

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nstrayer/watcher-on-the-wall/internal/backend"
	"github.com/nstrayer/watcher-on-the-wall/internal/backend/claudecode"
	"github.com/nstrayer/watcher-on-the-wall/internal/config"
	"github.com/nstrayer/watcher-on-the-wall/internal/daemon"
	"github.com/nstrayer/watcher-on-the-wall/internal/git"
	"github.com/nstrayer/watcher-on-the-wall/internal/ipc"
	"github.com/nstrayer/watcher-on-the-wall/internal/orchestrator"
	"github.com/nstrayer/watcher-on-the-wall/internal/permissions"
	"github.com/nstrayer/watcher-on-the-wall/internal/store"
	"github.com/nstrayer/watcher-on-the-wall/internal/watcher"
	"github.com/spf13/cobra"
)

var foreground bool

var startCmd = &cobra.Command{
	Use:   "start",
	Short: "Start the watcher daemon",
	Long:  `Starts the background daemon that watches for new commits and runs agents.`,
	RunE:  runStart,
}

func init() {
	startCmd.Flags().BoolVar(&foreground, "foreground", false, "run in foreground instead of daemonizing")
	rootCmd.AddCommand(startCmd)
}

func runStart(cmd *cobra.Command, args []string) error {
	repoRoot, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("getting working directory: %w", err)
	}

	// Daemonize unless --foreground is set.
	if !foreground {
		isParent, err := daemon.Daemonize()
		if err != nil {
			return fmt.Errorf("daemonizing: %w", err)
		}
		if isParent {
			fmt.Println("Watcher daemon started.")
			return nil
		}
	}

	// Load config.
	cfg, err := config.Load(repoRoot, configPath)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	// Set up daemon.
	d := daemon.New(repoRoot)
	if err := d.WritePID(); err != nil {
		return fmt.Errorf("writing PID file: %w", err)
	}

	// Set up IPC server.
	ipcServer, err := ipc.NewServer(repoRoot)
	if err != nil {
		return fmt.Errorf("starting IPC server: %w", err)
	}
	ipcServer.Accept()
	d.OnCleanup(func() { ipcServer.Close() })

	// Open SQLite database.
	db, err := store.Open(filepath.Join(repoRoot, ".watcher", "watcher.db"))
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	d.OnCleanup(func() { db.Close() })

	// Set up git repo and watcher.
	repo := git.NewRepo(repoRoot)
	tracker := &store.RepoTracker{Store: db, RepoPath: repoRoot}
	w := watcher.New(repo, tracker, 0)

	// Set up backend.
	be := claudecode.New()

	// Set up in-memory proposal store, pre-populated from DB.
	proposals := newProposalStore()
	pending, err := db.ListPendingProposals(context.Background())
	if err != nil {
		log.Printf("warning: failed to load pending proposals from DB: %v", err)
	}
	for _, p := range pending {
		proposals.Restore(p.ID, p.RepoPath, p.AgentName, p.Reasoning, p.Diff)
	}

	// Set up orchestrator.
	handler := &ipcResultHandler{server: ipcServer, store: proposals, db: db}
	orch := orchestrator.New(cfg, repo, be, handler)

	// Start watching.
	ctx, cancel := context.WithCancel(context.Background())
	d.OnCleanup(func() { cancel() })

	events, err := w.Watch(ctx)
	if err != nil {
		cancel()
		return fmt.Errorf("starting watcher: %w", err)
	}

	// Process events in a goroutine.
	go func() {
		for event := range events {
			orch.HandleEvent(ctx, event)
		}
	}()

	// Handle incoming IPC messages.
	go func() {
		for msg := range ipcServer.Incoming() {
			handleIPCMessage(msg, ipcServer, d, cfg, repo, proposals, db)
		}
	}()

	if foreground {
		fmt.Println("Watcher running in foreground. Press Ctrl+C to stop.")
	}

	log.Printf("Watcher daemon started (PID %d), watching %d agents", os.Getpid(), len(cfg.Agents))

	// Block until signal.
	sig := d.WaitForSignal()
	log.Printf("Received %v, shutting down", sig)
	orch.Flush()

	return nil
}

// pendingProposal stores a proposal awaiting user review.
type pendingProposal struct {
	RepoPath string
	Agent    config.Agent
	Result   *backend.Result
}

// proposalStore manages pending proposals that need user approval.
type proposalStore struct {
	mu        sync.Mutex
	proposals map[string]pendingProposal
	counter   int
}

func newProposalStore() *proposalStore {
	return &proposalStore{proposals: make(map[string]pendingProposal)}
}

func (s *proposalStore) Add(repoPath string, agent config.Agent, result *backend.Result) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counter++
	id := fmt.Sprintf("proposal-%d", s.counter)
	s.proposals[id] = pendingProposal{RepoPath: repoPath, Agent: agent, Result: result}
	return id
}

// Restore re-populates a proposal from DB state (no file changes available).
func (s *proposalStore) Restore(id, repoPath, agentName, reasoning, diff string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.proposals[id] = pendingProposal{
		RepoPath: repoPath,
		Agent:    config.Agent{Name: agentName},
		Result:   &backend.Result{Reasoning: reasoning},
	}
	// Keep counter above any restored numeric ID to avoid collisions.
	var n int
	if _, err := fmt.Sscanf(id, "proposal-%d", &n); err == nil && n > s.counter {
		s.counter = n
	}
}

func (s *proposalStore) Get(id string) (pendingProposal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.proposals[id]
	return p, ok
}

func (s *proposalStore) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.proposals, id)
}

// ipcResultHandler sends agent results over IPC and persists to the database.
type ipcResultHandler struct {
	server *ipc.Server
	store  *proposalStore
	db     *store.Store
}

func (h *ipcResultHandler) HandleCommitDetected(repoPath, branch, commitSHA string) {
	h.server.Broadcast(ipc.Message{
		Type: ipc.MsgCommitDetected,
		Payload: ipc.CommitDetectedPayload{
			RepoPath:   repoPath,
			Branch:     branch,
			CommitSHA:  commitSHA,
			DetectedAt: time.Now(),
		},
	})
}

func (h *ipcResultHandler) HandleAgentStart(repoPath string, agent config.Agent, commitSHA string) int64 {
	now := time.Now()

	run := &store.AgentRun{
		RepoPath:  repoPath,
		AgentName: agent.Name,
		CommitSHA: commitSHA,
		Status:    "running",
		StartedAt: now,
	}
	runID, err := h.db.InsertAgentRun(context.Background(), run)
	if err != nil {
		log.Printf("db: failed to insert agent run: %v", err)
	}

	h.server.Broadcast(ipc.Message{
		Type: ipc.MsgAgentStarted,
		Payload: ipc.AgentStartedPayload{
			RepoPath:  repoPath,
			AgentName: agent.Name,
			CommitSHA: commitSHA,
			StartedAt: now,
		},
	})

	return runID
}

func (h *ipcResultHandler) HandleAgentEnd(repoPath string, runID int64, agent config.Agent, commitSHA string, result *backend.Result, runErr error) {
	now := time.Now()
	status := "completed"
	var reasoning, errMsg string

	if runErr != nil {
		status = "failed"
		errMsg = runErr.Error()
	} else if result != nil {
		reasoning = result.Reasoning
		if result.Error != nil {
			status = "failed"
			errMsg = result.Error.Error()
		}
	}

	if err := h.db.UpdateAgentRun(context.Background(), runID, status, reasoning, errMsg, now); err != nil {
		log.Printf("db: failed to update agent run: %v", err)
	}

	h.server.Broadcast(ipc.Message{
		Type: ipc.MsgAgentCompleted,
		Payload: ipc.AgentCompletedPayload{
			RepoPath:  repoPath,
			AgentName: agent.Name,
			CommitSHA: commitSHA,
			Reasoning: reasoning,
			Success:   status == "completed",
			Error:     errMsg,
			EndedAt:   now,
		},
	})
}

func (h *ipcResultHandler) HandleReport(repoPath string, agent config.Agent, result *backend.Result) {
	h.server.Broadcast(ipc.Message{
		Type: ipc.MsgReportReady,
		Payload: ipc.ReportReadyPayload{
			RepoPath:  repoPath,
			AgentName: agent.Name,
			Reasoning: result.Reasoning,
		},
	})
}

func (h *ipcResultHandler) HandleProposal(repoPath string, runID int64, agent config.Agent, result *backend.Result) {
	id := h.store.Add(repoPath, agent, result)

	// Build a summary diff from file changes.
	var diff string
	for path := range result.FileChanges {
		diff += fmt.Sprintf("modified: %s\n", path)
	}

	now := time.Now()

	// Persist proposal to database (skip if run insertion failed -- runID 0
	// would violate the foreign key constraint).
	if runID != 0 {
		dbProposal := &store.Proposal{
			ID:        id,
			RunID:     runID,
			RepoPath:  repoPath,
			AgentName: agent.Name,
			Reasoning: result.Reasoning,
			Diff:      diff,
			Status:    "pending",
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := h.db.InsertProposal(context.Background(), dbProposal); err != nil {
			log.Printf("db: failed to insert proposal: %v", err)
		}
	}

	h.server.Broadcast(ipc.Message{
		Type: ipc.MsgProposalReady,
		Payload: ipc.ProposalReadyPayload{
			RepoPath:  repoPath,
			ID:        id,
			AgentName: agent.Name,
			Reasoning: result.Reasoning,
			Diff:      diff,
			CreatedAt: now,
		},
	})
}

func handleIPCMessage(msg ipc.Message, server *ipc.Server, d *daemon.Daemon, cfg *config.Config, repo *git.Repo, proposals *proposalStore, db *store.Store) {
	switch msg.Type {
	case ipc.MsgStatusRequest:
		running, pid := d.IsRunning()
		server.Broadcast(ipc.Message{
			Type: ipc.MsgStatusResponse,
			Payload: ipc.StatusResponsePayload{
				Running:    running,
				PID:        pid,
				AgentCount: len(cfg.Agents),
			},
		})
	case ipc.MsgHistoryRequest:
		ctx := context.Background()
		runs, err := db.ListAgentRuns(ctx, 50, "")
		if err != nil {
			log.Printf("history: failed to list agent runs: %v", err)
		}
		pendingProps, err := db.ListPendingProposals(ctx)
		if err != nil {
			log.Printf("history: failed to list pending proposals: %v", err)
		}

		var runSummaries []ipc.AgentRunSummary
		for _, r := range runs {
			s := ipc.AgentRunSummary{
				ID:        r.ID,
				RepoPath:  r.RepoPath,
				AgentName: r.AgentName,
				CommitSHA: r.CommitSHA,
				Status:    r.Status,
				Reasoning: r.Reasoning,
				Error:     r.Error,
				StartedAt: r.StartedAt,
			}
			if r.EndedAt != nil {
				s.EndedAt = *r.EndedAt
			}
			runSummaries = append(runSummaries, s)
		}

		var propSummaries []ipc.ProposalSummary
		for _, p := range pendingProps {
			propSummaries = append(propSummaries, ipc.ProposalSummary{
				ID:        p.ID,
				RepoPath:  p.RepoPath,
				AgentName: p.AgentName,
				CommitSHA: p.CommitSHA,
				Reasoning: p.Reasoning,
				Diff:      p.Diff,
				Status:    p.Status,
				CreatedAt: p.CreatedAt,
			})
		}

		server.Broadcast(ipc.Message{
			Type: ipc.MsgHistoryResponse,
			Payload: ipc.HistoryResponsePayload{
				Runs:      runSummaries,
				Proposals: propSummaries,
			},
		})
	case ipc.MsgApproveProposal:
		if p, ok := msg.Payload.(ipc.ProposalActionPayload); ok {
			proposal, found := proposals.Get(p.ID)
			if !found {
				log.Printf("approve: unknown proposal %s", p.ID)
				return
			}
			if len(proposal.Result.FileChanges) == 0 {
				log.Printf("approve: proposal %s has no file changes to apply", p.ID)
				return
			}
			// Pass 1: validate all paths before writing anything.
			type validatedFile struct {
				safePath string
				absPath  string
				content  string
			}
			var validated []validatedFile
			for relPath, content := range proposal.Result.FileChanges {
				safePath, err := safeRepoPath(repo.Path, relPath)
				if err != nil {
					log.Printf("approve: invalid path %q: %v", relPath, err)
					return
				}
				if !permissions.IsAllowed(safePath, proposal.Agent.CanEdit) {
					log.Printf("approve: agent %s not allowed to edit %q", proposal.Agent.Name, safePath)
					return
				}
				validated = append(validated, validatedFile{
					safePath: safePath,
					absPath:  filepath.Join(repo.Path, safePath),
					content:  content,
				})
			}
			// Pass 2: write all validated files.
			var files []string
			for _, vf := range validated {
				if err := os.MkdirAll(filepath.Dir(vf.absPath), 0o755); err != nil {
					log.Printf("approve: creating dirs for %s: %v", vf.safePath, err)
					return
				}
				mode := os.FileMode(0o644)
				if info, err := os.Stat(vf.absPath); err == nil {
					mode = info.Mode()
				}
				if err := os.WriteFile(vf.absPath, []byte(vf.content), mode); err != nil {
					log.Printf("approve: writing %s: %v", vf.safePath, err)
					return
				}
				files = append(files, vf.safePath)
			}
			if err := repo.Add(files...); err != nil {
				log.Printf("approve: staging files: %v", err)
				return
			}
			commitMsg := orchestrator.WatcherCommitMessage(proposal.Agent.Name, proposal.Result.Reasoning)
			if _, err := repo.CommitChanges(commitMsg); err != nil {
				log.Printf("approve: commit failed: %v", err)
				return
			}
			proposals.Remove(p.ID)
			if err := db.UpdateProposalStatus(context.Background(), p.ID, "approved"); err != nil {
				log.Printf("db: failed to update proposal status: %v", err)
			}
			log.Printf("approved and committed proposal %s from %s", p.ID, proposal.Agent.Name)
		}
	case ipc.MsgRejectProposal:
		if p, ok := msg.Payload.(ipc.ProposalActionPayload); ok {
			proposals.Remove(p.ID)
			if err := db.UpdateProposalStatus(context.Background(), p.ID, "rejected"); err != nil {
				log.Printf("db: failed to update proposal status: %v", err)
			}
			log.Printf("rejected proposal %s", p.ID)
		}
	}
}

// safeRepoPath cleans a file path from agent output and validates it stays
// within the repository root after symlink resolution. Returns the cleaned
// relative path.
func safeRepoPath(repoRoot, path string) (string, error) {
	cleaned := filepath.Clean(path)
	if filepath.IsAbs(cleaned) {
		rel, err := filepath.Rel(repoRoot, cleaned)
		if err != nil {
			return "", fmt.Errorf("absolute path %q is not within repo", path)
		}
		cleaned = rel
	}
	// Reject paths that escape the repo via "..".
	if strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || cleaned == ".." {
		return "", fmt.Errorf("path %q escapes repository root", path)
	}

	// Resolve symlinks to ensure the real destination is inside the repo.
	// Resolve the repo root canonically first.
	canonRoot, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return "", fmt.Errorf("resolving repo root: %w", err)
	}
	// Walk up the path to find the nearest existing ancestor and resolve
	// symlinks. This prevents bypasses where a symlinked component has a
	// non-existent child (EvalSymlinks would fail on the full parent).
	absTarget := filepath.Join(repoRoot, cleaned)
	cur := absTarget
	for {
		canonCur, err := filepath.EvalSymlinks(cur)
		if err == nil {
			// cur exists -- verify it resolves under repo root.
			if !strings.HasPrefix(canonCur, canonRoot+string(filepath.Separator)) && canonCur != canonRoot {
				return "", fmt.Errorf("path %q resolves outside repository root via symlink", path)
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			// Reached filesystem root without finding an existing ancestor.
			return "", fmt.Errorf("path %q has no existing ancestor within repo", path)
		}
		cur = parent
	}

	return cleaned, nil
}
