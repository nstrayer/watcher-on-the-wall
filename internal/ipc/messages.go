package ipc

import (
	"encoding/json"
	"fmt"
	"time"
)

// MessageType identifies the kind of IPC message.
type MessageType string

const (
	// Daemon -> TUI messages
	MsgCommitDetected MessageType = "commit_detected"
	MsgAgentStarted   MessageType = "agent_started"
	MsgAgentCompleted MessageType = "agent_completed"
	MsgProposalReady  MessageType = "proposal_ready"
	MsgReportReady    MessageType = "report_ready"
	MsgStatusResponse MessageType = "status_response"

	// TUI -> Daemon messages
	MsgApproveProposal MessageType = "approve_proposal"
	MsgRejectProposal  MessageType = "reject_proposal"
	MsgStatusRequest   MessageType = "status_request"
	MsgHistoryRequest  MessageType = "history_request"

	// Daemon -> TUI history response
	MsgHistoryResponse MessageType = "history_response"

	// Registry management
	MsgRegistryReload  MessageType = "registry_reload"  // TUI/CLI -> Daemon: re-read registry
	MsgRegistryUpdated MessageType = "registry_updated" // Daemon -> TUI/CLI: confirms reload

	// Config management
	MsgConfigReload  MessageType = "config_reload"  // TUI -> Daemon: re-read config for a repo
	MsgConfigUpdated MessageType = "config_updated" // Daemon -> TUI: confirms config reload
)

// Message is the envelope for all IPC communication.
type Message struct {
	Type    MessageType `json:"type"`
	Payload any         `json:"payload"`
}

// UnmarshalJSON decodes a Message, using the Type field to unmarshal Payload
// into the correct concrete struct type instead of map[string]any.
func (m *Message) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type    MessageType     `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	m.Type = raw.Type

	if len(raw.Payload) == 0 {
		return nil
	}

	var payload any
	switch raw.Type {
	case MsgCommitDetected:
		var p CommitDetectedPayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgAgentStarted:
		var p AgentStartedPayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgAgentCompleted:
		var p AgentCompletedPayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgProposalReady:
		var p ProposalReadyPayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgReportReady:
		var p ReportReadyPayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgApproveProposal, MsgRejectProposal:
		var p ProposalActionPayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgStatusResponse:
		var p StatusResponsePayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgHistoryResponse:
		var p HistoryResponsePayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgRegistryUpdated:
		var p RegistryUpdatedPayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgConfigReload:
		var p ConfigReloadPayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgConfigUpdated:
		var p ConfigUpdatedPayload
		if err := json.Unmarshal(raw.Payload, &p); err != nil {
			return fmt.Errorf("decoding %s payload: %w", raw.Type, err)
		}
		payload = p
	case MsgRegistryReload, MsgStatusRequest, MsgHistoryRequest:
		// No payload to decode.
	default:
		// Unknown type -- keep raw JSON as-is for forward compat.
		var generic any
		_ = json.Unmarshal(raw.Payload, &generic)
		payload = generic
	}

	m.Payload = payload
	return nil
}

// CommitDetectedPayload is sent when the orchestrator receives a commit event.
type CommitDetectedPayload struct {
	RepoPath   string    `json:"repo_path"`
	Branch     string    `json:"branch"`
	CommitSHA  string    `json:"commit_sha"`
	DetectedAt time.Time `json:"detected_at"`
}

// AgentStartedPayload is sent when an agent begins running.
type AgentStartedPayload struct {
	RepoPath  string    `json:"repo_path"`
	AgentName string    `json:"agent_name"`
	CommitSHA string    `json:"commit_sha"`
	StartedAt time.Time `json:"started_at"`
}

// AgentCompletedPayload is sent when an agent finishes running.
type AgentCompletedPayload struct {
	RepoPath  string    `json:"repo_path"`
	AgentName string    `json:"agent_name"`
	CommitSHA string    `json:"commit_sha"`
	Reasoning string    `json:"reasoning"`
	Success   bool      `json:"success"`
	Error     string    `json:"error,omitempty"`
	EndedAt   time.Time `json:"ended_at"`
}

// ProposalReadyPayload is sent when an agent with can_commit:prompt produces changes.
type ProposalReadyPayload struct {
	RepoPath  string    `json:"repo_path"`
	ID        string    `json:"id"`
	AgentName string    `json:"agent_name"`
	CommitSHA string    `json:"commit_sha"`
	Reasoning string    `json:"reasoning"`
	Diff      string    `json:"diff"`
	CreatedAt time.Time `json:"created_at"`
}

// ReportReadyPayload is sent when an agent with can_commit:false produces a report.
type ReportReadyPayload struct {
	RepoPath  string    `json:"repo_path"`
	AgentName string    `json:"agent_name"`
	CommitSHA string    `json:"commit_sha"`
	Reasoning string    `json:"reasoning"`
	CreatedAt time.Time `json:"created_at"`
}

// ProposalActionPayload is sent by the TUI to approve or reject a proposal.
type ProposalActionPayload struct {
	ID string `json:"id"`
}

// StatusResponsePayload is returned in response to a status request.
type StatusResponsePayload struct {
	Running        bool          `json:"running"`
	PID            int           `json:"pid"`
	Uptime         time.Duration `json:"uptime"`
	AgentCount     int           `json:"agent_count"`
	PendingCount   int           `json:"pending_count"`
	RecentActivity []string      `json:"recent_activity"`
}

// AgentRunSummary is a lightweight view of an agent run for history responses.
type AgentRunSummary struct {
	ID        int64     `json:"id"`
	RepoPath  string    `json:"repo_path"`
	AgentName string    `json:"agent_name"`
	CommitSHA string    `json:"commit_sha"`
	Status    string    `json:"status"`
	Reasoning string    `json:"reasoning"`
	Error     string    `json:"error,omitempty"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitempty"`
}

// ProposalSummary is a lightweight view of a proposal for history responses.
type ProposalSummary struct {
	ID        string    `json:"id"`
	RepoPath  string    `json:"repo_path"`
	AgentName string    `json:"agent_name"`
	CommitSHA string    `json:"commit_sha"`
	Reasoning string    `json:"reasoning"`
	Diff      string    `json:"diff"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// HistoryResponsePayload is sent in response to a history request.
type HistoryResponsePayload struct {
	Runs      []AgentRunSummary `json:"runs"`
	Proposals []ProposalSummary `json:"proposals"`
}

// RegistryUpdatedPayload confirms a registry reload.
type RegistryUpdatedPayload struct {
	RepoCount int `json:"repo_count"`
}

// ConfigReloadPayload requests the daemon to reload config for a specific repo.
type ConfigReloadPayload struct {
	RepoPath string `json:"repo_path"`
}

// ConfigUpdatedPayload confirms a config reload for a repo.
type ConfigUpdatedPayload struct {
	RepoPath   string `json:"repo_path"`
	AgentCount int    `json:"agent_count"`
}
