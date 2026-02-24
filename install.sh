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
    OLD_PID="$(cat "$PID_FILE")"
    echo "Restarting running daemon..."
    "$INSTALL_DIR/watcher" stop
    # Wait for old process to exit before starting a new one.
    for i in $(seq 1 30); do
        kill -0 "$OLD_PID" 2>/dev/null || break
        sleep 0.1
    done
    if kill -0 "$OLD_PID" 2>/dev/null; then
        echo "Warning: old daemon (PID $OLD_PID) did not exit in time. Skipping restart."
    else
        "$INSTALL_DIR/watcher" start
        echo "Daemon restarted with new binary."
    fi
fi

echo "Done. Run 'watcher --help' to get started."
