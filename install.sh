#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"

echo "Building watcher..."
go build -o watcher ./cmd/watcher

echo "Installing to ${INSTALL_DIR}/watcher..."
# Try without sudo first; fall back to sudo if mkdir or mv fails.
if mkdir -p "$INSTALL_DIR" 2>/dev/null && mv watcher "$INSTALL_DIR/watcher" 2>/dev/null; then
    :
else
    sudo mkdir -p "$INSTALL_DIR"
    sudo mv watcher "$INSTALL_DIR/watcher"
fi

echo "Done. Run 'watcher --help' to get started."
