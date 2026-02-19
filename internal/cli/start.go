package cli

import (
	"context"
	"fmt"
	"log"
	"os"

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
	handler := &ipcResultHandler{server: ipcServer}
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
			handleIPCMessage(msg, ipcServer, d, cfg)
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

// ipcResultHandler sends agent results over IPC.
type ipcResultHandler struct {
	server *ipc.Server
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
	h.server.Broadcast(ipc.Message{
		Type: ipc.MsgProposalReady,
		Payload: ipc.ProposalReadyPayload{
			AgentName: agent.Name,
			Reasoning: result.Reasoning,
		},
	})
}

func handleIPCMessage(msg ipc.Message, server *ipc.Server, d *daemon.Daemon, cfg *config.Config) {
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
	}
}
