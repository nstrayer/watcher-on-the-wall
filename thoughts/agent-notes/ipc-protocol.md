# IPC Protocol

## Transport

Unix domain socket at `~/.config/watcher/watcher.sock`.
Socket permissions: 0o600 (owner only).
Newline-delimited JSON messages.

## Message types

| Type                | Direction       | Payload type               |
|---------------------|-----------------|----------------------------|
| `commit_detected`   | Daemon -> TUI   | `CommitDetectedPayload`    |
| `agent_started`     | Daemon -> TUI   | `AgentStartedPayload`      |
| `agent_completed`   | Daemon -> TUI   | `AgentCompletedPayload`    |
| `proposal_ready`    | Daemon -> TUI   | `ProposalReadyPayload`     |
| `report_ready`      | Daemon -> TUI   | `ReportReadyPayload`       |
| `approve_proposal`  | TUI -> Daemon   | `ProposalActionPayload`    |
| `reject_proposal`   | TUI -> Daemon   | `ProposalActionPayload`    |
| `status_request`    | TUI -> Daemon   | (none)                     |
| `status_response`   | Daemon -> TUI   | `StatusResponsePayload`    |
| `history_request`   | TUI -> Daemon   | (none)                     |
| `history_response`  | Daemon -> TUI   | `HistoryResponsePayload`   |
| `registry_reload`   | CLI -> Daemon   | (none)                     |
| `registry_updated`  | Daemon -> CLI   | `RegistryUpdatedPayload`   |

## Multi-repo identification

All event payloads (`CommitDetected`, `AgentStarted`, `AgentCompleted`,
`ProposalReady`, `ReportReady`) now include a `repo_path` field (added in
the multi-repo feature). History payloads (`AgentRunSummary`, `ProposalSummary`)
also include `repo_path`.

## Forward compatibility

`Message.UnmarshalJSON` uses a two-pass approach: unmarshal envelope to get type,
then unmarshal payload based on type. Unknown types keep raw JSON for forward compat.
Messages with no payload (`registry_reload`, `status_request`, `history_request`)
skip payload decoding.

## Registry reload flow

1. `init` command sends `registry_reload` after registering a repo.
2. Daemon re-reads `registry.yml`, starts/stops repo runners as needed.
3. Daemon broadcasts `registry_updated` with new repo count.
