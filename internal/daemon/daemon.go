package daemon

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
)

// DefaultPIDPath is the PID file location relative to the repo root.
const DefaultPIDPath = ".watcher/daemon.pid"

// Daemon manages the background watcher process lifecycle.
type Daemon struct {
	repoRoot string
	pidPath  string
	cleanup  []func()
}

// New creates a new Daemon for the given repo root.
func New(repoRoot string) *Daemon {
	return &Daemon{
		repoRoot: repoRoot,
		pidPath:  filepath.Join(repoRoot, DefaultPIDPath),
	}
}

// OnCleanup registers a function to be called during shutdown.
func (d *Daemon) OnCleanup(fn func()) {
	d.cleanup = append(d.cleanup, fn)
}

// WritePID writes the current process PID to the PID file.
func (d *Daemon) WritePID() error {
	dir := filepath.Dir(d.pidPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating PID directory: %w", err)
	}
	pid := os.Getpid()
	return os.WriteFile(d.pidPath, []byte(strconv.Itoa(pid)), 0o644)
}

// RemovePID removes the PID file.
func (d *Daemon) RemovePID() {
	_ = os.Remove(d.pidPath)
}

// ReadPID reads the daemon PID from the PID file.
func (d *Daemon) ReadPID() (int, error) {
	data, err := os.ReadFile(d.pidPath)
	if err != nil {
		return 0, fmt.Errorf("reading PID file: %w", err)
	}
	pid, err := strconv.Atoi(string(data))
	if err != nil {
		return 0, fmt.Errorf("parsing PID: %w", err)
	}
	return pid, nil
}

// IsRunning checks if a daemon process is currently running.
func (d *Daemon) IsRunning() (bool, int) {
	pid, err := d.ReadPID()
	if err != nil {
		return false, 0
	}
	// Check if the process exists.
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false, 0
	}
	// On Unix, FindProcess always succeeds. Use signal 0 to check existence.
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		return false, 0
	}
	return true, pid
}

// Stop sends SIGTERM to the running daemon.
func (d *Daemon) Stop() error {
	pid, err := d.ReadPID()
	if err != nil {
		return fmt.Errorf("no running daemon found: %w", err)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("finding process: %w", err)
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		return fmt.Errorf("sending SIGTERM: %w", err)
	}
	return nil
}

// WaitForSignal blocks until SIGTERM or SIGINT is received, then runs cleanup.
func (d *Daemon) WaitForSignal() os.Signal {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	sig := <-sigCh
	signal.Stop(sigCh)

	// Run cleanup in reverse order.
	for i := len(d.cleanup) - 1; i >= 0; i-- {
		d.cleanup[i]()
	}
	d.RemovePID()

	return sig
}

// Daemonize forks the current process to the background.
// Returns true in the parent (which should exit), false in the child.
func Daemonize() (bool, error) {
	// If we're already the child (re-executed), continue.
	if os.Getenv("WATCHER_DAEMON") == "1" {
		return false, nil
	}

	// Re-exec ourselves with the daemon flag.
	exe, err := os.Executable()
	if err != nil {
		return false, fmt.Errorf("getting executable path: %w", err)
	}

	env := append(os.Environ(), "WATCHER_DAEMON=1")
	attr := &os.ProcAttr{
		Dir:   "",
		Env:   env,
		Files: []*os.File{os.Stdin, os.Stdout, os.Stderr},
	}

	proc, err := os.StartProcess(exe, os.Args, attr)
	if err != nil {
		return false, fmt.Errorf("starting daemon process: %w", err)
	}

	// Release the child process so it can run independently.
	if err := proc.Release(); err != nil {
		return false, fmt.Errorf("releasing daemon process: %w", err)
	}

	return true, nil
}
