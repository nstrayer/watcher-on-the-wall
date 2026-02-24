#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"

echo "Building watcher..."
go build -o watcher ./cmd/watcher

echo "Installing to ${INSTALL_DIR}/watcher..."
# Try without sudo first; fall back to sudo only if needed.
if mkdir -p "$INSTALL_DIR" && mv watcher "$INSTALL_DIR/watcher"; then
    :
else
    echo "Retrying with sudo..."
    sudo mkdir -p "$INSTALL_DIR"
    sudo mv watcher "$INSTALL_DIR/watcher"
fi

# Restart daemon if one is currently running so it picks up the new binary.
PID_FILE="${XDG_CONFIG_HOME:-$HOME/.config}/watcher/daemon.pid"
if [ -f "$PID_FILE" ] && kill -0 "$(cat "$PID_FILE")" 2>/dev/null; then
    echo "Restarting running daemon..."
    watcher stop
    watcher start
    echo "Daemon restarted with new binary."
fi

echo "Done. Run 'watcher --help' to get started."
