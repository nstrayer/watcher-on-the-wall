#!/usr/bin/env bash
set -euo pipefail

INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"

echo "Building watcher..."
go build -o watcher ./cmd/watcher

echo "Installing to ${INSTALL_DIR}/watcher..."
if [ -w "$INSTALL_DIR" ]; then
    mkdir -p "$INSTALL_DIR"
    mv watcher "$INSTALL_DIR/watcher"
else
    sudo mkdir -p "$INSTALL_DIR"
    sudo mv watcher "$INSTALL_DIR/watcher"
fi

echo "Done. Run 'watcher --help' to get started."
