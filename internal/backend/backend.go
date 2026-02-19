package backend

import "context"

// Request holds the input for a backend agent run.
type Request struct {
	AgentName   string
	Prompt      string
	Diff        string
	RepoPath    string
	AllowedEdit []string // glob patterns for files the agent may modify
}

// Result holds the output from a backend agent run.
type Result struct {
	Reasoning   string
	FileChanges map[string]string // filepath -> new content
	Error       error
}

// Backend is the interface that agentic coding tools implement.
type Backend interface {
	// Run executes the agent with the given request and returns results.
	Run(ctx context.Context, req Request) (*Result, error)
}
