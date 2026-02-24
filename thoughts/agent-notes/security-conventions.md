# Security Conventions

## File permissions

- Global directory (`~/.config/watcher/`): 0o700 (owner only)
- `EnsureDir()` retroactively tightens permissions on pre-existing directories
  created by older versions with looser defaults.
- Config files written with 0o600.
- Registry uses atomic writes (temp file + rename) with 0o600 on the temp file.
- IPC socket: 0o600 after creation (`os.Chmod` in `ipc.NewServer`).

## Proposal approval path traversal guard

When approving proposals in `handleIPCMessage` (start.go), file paths from
agent results are validated before writing:

1. All paths are cleaned and joined with the repo root.
2. A `filepath.Rel` check ensures the resolved path stays within the repo root.
3. Only after all paths pass validation are any files written.
4. This is a two-pass approach: validate all, then write all.
