package ipc

import "time"

// MessageType identifies the kind of IPC message.
type MessageType string

const (
	// Daemon -> TUI messages
	MsgAgentStarted   MessageType = "agent_started"
	MsgAgentCompleted MessageType = "agent_completed"
	MsgProposalReady  MessageType = "proposal_ready"
	MsgReportReady    MessageType = "report_ready"
	MsgStatusResponse MessageType = "status_response"

	// TUI -> Daemon messages
	MsgApproveProposal MessageType = "approve_proposal"
	MsgRejectProposal  MessageType = "reject_proposal"
	MsgStatusRequest   MessageType = "status_request"
)

// Message is the envelope for all IPC communication.
type Message struct {
	Type    MessageType `json:"type"`
	Payload any         `json:"payload"`
}

// AgentStartedPayload is sent when an agent begins running.
type AgentStartedPayload struct {
	AgentName string    `json:"agent_name"`
	CommitSHA string    `json:"commit_sha"`
	StartedAt time.Time `json:"started_at"`
}

// AgentCompletedPayload is sent when an agent finishes running.
type AgentCompletedPayload struct {
	AgentName string    `json:"agent_name"`
	CommitSHA string    `json:"commit_sha"`
	Reasoning string    `json:"reasoning"`
	Success   bool      `json:"success"`
	Error     string    `json:"error,omitempty"`
	EndedAt   time.Time `json:"ended_at"`
}

// ProposalReadyPayload is sent when an agent with can_commit:prompt produces changes.
type ProposalReadyPayload struct {
	ID        string    `json:"id"`
	AgentName string    `json:"agent_name"`
	CommitSHA string    `json:"commit_sha"`
	Reasoning string    `json:"reasoning"`
	Diff      string    `json:"diff"`
	CreatedAt time.Time `json:"created_at"`
}

// ReportReadyPayload is sent when an agent with can_commit:false produces a report.
type ReportReadyPayload struct {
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
