package orchestrator

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/backend"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/config"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/git"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/permissions"
	"github.com/nicholasstrayer/watcher-on-the-wall/internal/watcher"
	"golang.org/x/sync/errgroup"
)

// AgentResult holds the outcome of running a single agent.
type AgentResult struct {
	Agent   config.Agent
	Result  *backend.Result
	Err     error
}

// ResultHandler is called after each agent completes.
type ResultHandler interface {
	HandleReport(agent config.Agent, result *backend.Result)
	HandleProposal(agent config.Agent, result *backend.Result)
}

// Orchestrator coordinates commit events, agent matching, and backend dispatch.
type Orchestrator struct {
	cfg       *config.Config
	repo      *git.Repo
	backend   backend.Backend
	handler   ResultHandler
	throttles map[string]*watcher.Throttle
}

// New creates an Orchestrator.
func New(cfg *config.Config, repo *git.Repo, be backend.Backend, handler ResultHandler) *Orchestrator {
	o := &Orchestrator{
		cfg:       cfg,
		repo:      repo,
		backend:   be,
		handler:   handler,
		throttles: make(map[string]*watcher.Throttle),
	}

	// Set up per-agent throttles.
	for _, agent := range cfg.Agents {
		a := agent // capture
		o.throttles[a.Name] = watcher.NewThrottle(
			string(a.Throttle.Strategy),
			a.Throttle.Wait,
			func(events []watcher.CommitEvent) {
				o.dispatchAgent(context.Background(), a, events)
			},
		)
	}

	return o
}

// HandleEvent processes a new commit event: matches agents and dispatches them.
func (o *Orchestrator) HandleEvent(ctx context.Context, event watcher.CommitEvent) {
	for _, agent := range o.cfg.Agents {
		if !matchesWatch(agent.Watch, event.Files) {
			continue
		}

		throttle := o.throttles[agent.Name]
		if throttle != nil {
			throttle.Handle(ctx, event)
		}
	}
}

// Flush forces all debounced agents to fire immediately.
func (o *Orchestrator) Flush() {
	for _, t := range o.throttles {
		t.Flush()
	}
}

// dispatchAgent runs a single agent against accumulated commit events.
func (o *Orchestrator) dispatchAgent(ctx context.Context, agent config.Agent, events []watcher.CommitEvent) {
	if len(events) == 0 {
		return
	}

	// Build accumulated diff from all events.
	diff := accumulateDiff(events)

	req := backend.Request{
		AgentName:   agent.Name,
		Prompt:      agent.Prompt,
		Diff:        diff,
		RepoPath:    o.repo.Path,
		AllowedEdit: agent.CanEdit,
	}

	result, err := o.backend.Run(ctx, req)
	if err != nil {
		log.Printf("orchestrator: agent %q failed: %v", agent.Name, err)
		return
	}

	if result.Error != nil {
		log.Printf("orchestrator: agent %q returned error: %v", agent.Name, result.Error)
		return
	}

	o.processResult(ctx, agent, result, events[len(events)-1].NewSHA)
}

// DispatchParallel runs multiple agents in parallel against the same event.
func (o *Orchestrator) DispatchParallel(ctx context.Context, agents []config.Agent, event watcher.CommitEvent) []AgentResult {
	var (
		mu      sync.Mutex
		results []AgentResult
	)

	g, ctx := errgroup.WithContext(ctx)

	for _, agent := range agents {
		a := agent
		g.Go(func() error {
			req := backend.Request{
				AgentName:   a.Name,
				Prompt:      a.Prompt,
				Diff:        event.Diff,
				RepoPath:    o.repo.Path,
				AllowedEdit: a.CanEdit,
			}

			result, err := o.backend.Run(ctx, req)

			mu.Lock()
			results = append(results, AgentResult{
				Agent:  a,
				Result: result,
				Err:    err,
			})
			mu.Unlock()

			return nil // don't cancel other agents on individual failure
		})
	}

	_ = g.Wait()
	return results
}

// processResult handles the output from an agent based on its can_commit policy.
func (o *Orchestrator) processResult(ctx context.Context, agent config.Agent, result *backend.Result, headSHA string) {
	// Check file permissions if there are file changes.
	if len(result.FileChanges) > 0 {
		changedFiles := make([]string, 0, len(result.FileChanges))
		for f := range result.FileChanges {
			changedFiles = append(changedFiles, f)
		}
		if err := permissions.Check(changedFiles, agent.CanEdit); err != nil {
			log.Printf("orchestrator: agent %q permission denied: %v", agent.Name, err)
			return
		}
	}

	switch agent.CanCommit {
	case config.CommitPolicyTrue:
		o.autoCommit(agent, result)
	case config.CommitPolicyPrompt:
		if o.handler != nil {
			o.handler.HandleProposal(agent, result)
		}
	case config.CommitPolicyFalse:
		if o.handler != nil {
			o.handler.HandleReport(agent, result)
		}
	}
}

// autoCommit writes file changes and creates a commit with the watcher prefix.
func (o *Orchestrator) autoCommit(agent config.Agent, result *backend.Result) {
	if len(result.FileChanges) == 0 {
		log.Printf("orchestrator: agent %q (auto-commit) produced no file changes", agent.Name)
		return
	}

	// Stage and commit.
	files := make([]string, 0, len(result.FileChanges))
	for f := range result.FileChanges {
		files = append(files, f)
	}

	if err := o.repo.Add(files...); err != nil {
		log.Printf("orchestrator: agent %q: failed to stage files: %v", agent.Name, err)
		return
	}

	message := fmt.Sprintf("[watcher][%s] %s", agent.Name, summarizeReasoning(result.Reasoning))
	if _, err := o.repo.CommitChanges(message); err != nil {
		log.Printf("orchestrator: agent %q: failed to commit: %v", agent.Name, err)
	}
}

// matchesWatch returns true if any of the changed files match the agent's watch patterns.
func matchesWatch(watchPatterns []string, changedFiles []string) bool {
	for _, file := range changedFiles {
		for _, pattern := range watchPatterns {
			matched, err := doublestar.Match(pattern, file)
			if err != nil {
				continue
			}
			if matched {
				return true
			}
		}
	}
	return false
}

// accumulateDiff merges diffs from multiple commit events.
func accumulateDiff(events []watcher.CommitEvent) string {
	var parts []string
	for _, e := range events {
		if e.Diff != "" {
			parts = append(parts, e.Diff)
		}
	}
	return strings.Join(parts, "\n")
}

// summarizeReasoning returns the first line of reasoning, or a default message.
func summarizeReasoning(reasoning string) string {
	if reasoning == "" {
		return "automated update"
	}
	lines := strings.SplitN(reasoning, "\n", 2)
	line := strings.TrimSpace(lines[0])
	if len(line) > 72 {
		line = line[:69] + "..."
	}
	return line
}
