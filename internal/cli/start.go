package cli

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/nicholasstrayer/watcher-on-the-wall/internal/backend"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/backend/claudecode"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/config"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/daemon"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/git"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/ipc"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/orchestrator"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/state"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/watcher"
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

	// Set up git repo, state, and watcher.
	repo := git.NewRepo(repoRoot)
	store := state.NewStore(repoRoot)

	w := watcher.New(repo, store, 0)

	// Set up backend.
	be := claudecode.New()

	// Set up orchestrator.
	proposals := newProposalStore()
	handler := &ipcResultHandler{server: ipcServer, store: proposals}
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
			handleIPCMessage(msg, ipcServer, d, cfg, repo, proposals)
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
	Agent  config.Agent
	Result *backend.Result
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

func (s *proposalStore) Add(agent config.Agent, result *backend.Result) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counter++
	id := fmt.Sprintf("proposal-%d", s.counter)
	s.proposals[id] = pendingProposal{Agent: agent, Result: result}
	return id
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

// ipcResultHandler sends agent results over IPC.
type ipcResultHandler struct {
	server *ipc.Server
	store  *proposalStore
}

func (h *ipcResultHandler) HandleReport(agent config.Agent, result *backend.Result) {
	h.server.Broadcast(ipc.Message{
		Type: ipc.MsgReportReady,
		Payload: ipc.ReportReadyPayload{
			AgentName: agent.Name,
			Reasoning: result.Reasoning,
		},
	})
}

func (h *ipcResultHandler) HandleProposal(agent config.Agent, result *backend.Result) {
	id := h.store.Add(agent, result)

	// Build a summary diff from file changes.
	var diff string
	for path := range result.FileChanges {
		diff += fmt.Sprintf("modified: %s\n", path)
	}

	h.server.Broadcast(ipc.Message{
		Type: ipc.MsgProposalReady,
		Payload: ipc.ProposalReadyPayload{
			ID:        id,
			AgentName: agent.Name,
			Reasoning: result.Reasoning,
			Diff:      diff,
			CreatedAt: time.Now(),
		},
	})
}

func handleIPCMessage(msg ipc.Message, server *ipc.Server, d *daemon.Daemon, cfg *config.Config, repo *git.Repo, store *proposalStore) {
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
	case ipc.MsgApproveProposal:
		if p, ok := msg.Payload.(ipc.ProposalActionPayload); ok {
			proposal, found := store.Get(p.ID)
			if !found {
				log.Printf("approve: unknown proposal %s", p.ID)
				return
			}
			// Apply file changes and commit.
			var files []string
			for path, content := range proposal.Result.FileChanges {
				if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
					log.Printf("approve: writing %s: %v", path, err)
					return
				}
				files = append(files, path)
			}
			if err := repo.Add(files...); err != nil {
				log.Printf("approve: staging files: %v", err)
				return
			}
			commitMsg := fmt.Sprintf("[watcher][%s] %s", proposal.Agent.Name, proposal.Result.Reasoning)
			if _, err := repo.CommitChanges(commitMsg); err != nil {
				log.Printf("approve: commit failed: %v", err)
				return
			}
			store.Remove(p.ID)
			log.Printf("approved and committed proposal %s from %s", p.ID, proposal.Agent.Name)
		}
	case ipc.MsgRejectProposal:
		if p, ok := msg.Payload.(ipc.ProposalActionPayload); ok {
			store.Remove(p.ID)
			log.Printf("rejected proposal %s", p.ID)
		}
	}
}
