package paths

import (
	"log"
	"os"
	"path/filepath"
)

const dirName = "watcher"

// GlobalDir returns the path to the global watcher directory.
// Uses $XDG_CONFIG_HOME/watcher/ if set, otherwise ~/.config/watcher/.
func GlobalDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, dirName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", dirName), nil
}

// ConfigPath returns the path to the global config file.
func ConfigPath() (string, error) {
	dir, err := GlobalDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.yml"), nil
}

// RegistryPath returns the path to the registry file.
func RegistryPath() (string, error) {
	dir, err := GlobalDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "registry.yml"), nil
}

// DBPath returns the path to the SQLite database.
func DBPath() (string, error) {
	dir, err := GlobalDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "watcher.db"), nil
}

// PIDPath returns the path to the daemon PID file.
func PIDPath() (string, error) {
	dir, err := GlobalDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "daemon.pid"), nil
}

// SocketPath returns the path to the IPC Unix socket.
func SocketPath() (string, error) {
	dir, err := GlobalDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "watcher.sock"), nil
}

// EnsureDir creates the global directory if it does not exist and tightens
// permissions on pre-existing directories (e.g. from older versions).
func EnsureDir() (string, error) {
	dir, err := GlobalDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// Tighten permissions on pre-existing directories that may have been
	// created with looser defaults by an earlier version.
	if err := os.Chmod(dir, 0o700); err != nil {
		log.Printf("warning: failed to tighten permissions on %s: %v", dir, err)
	}
	return dir, nil
}
