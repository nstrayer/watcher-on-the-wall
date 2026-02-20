package tui

// ActionType identifies the kind of user action on a proposal.
type ActionType int

const (
	ActionApprove ActionType = iota
	ActionReject
)

// Action represents a user decision on a proposal.
type Action struct {
	Type       ActionType
	ProposalID string
}
