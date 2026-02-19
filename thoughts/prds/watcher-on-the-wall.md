# PRD: Watcher on the Wall

**Status:** Draft v3
**Created:** 2026-02-19
**Last revised:** 2026-02-19

## Problem Statement

Existing CI/CD pipelines are good at catching mechanical failures — broken tests, lint violations, failed builds — but they can't handle judgment-based checks like "are the docs still accurate after this change?" or "does the changelog reflect what just happened?" These nuanced quality checks currently fall to human reviewers (who are inconsistent), brittle custom scripts (which lack context), or nobody at all (which is the most common case).

The result is gradual, invisible quality erosion. Documentation drifts from reality. New team members learn wrong things from stale docs. Reviewers spend time on mechanical verification instead of architectural feedback. No single commit causes a crisis — it's a slow accumulation of staleness that's hard to prioritize because there's never an acute failure moment.

This pain compounds with scale. Small teams can absorb it, but as codebases grow, teams expand, and APIs become public-facing, the cost of undetected drift becomes significant.

## Target Users

Mid-to-large engineering teams maintaining codebases where:

- Documentation accuracy matters (public APIs, developer platforms, open-source projects)
- Code review is a bottleneck because reviewers spend time on mechanical checks
- Compliance or quality standards require consistent enforcement across changes
- The codebase has grown past the point where any single person knows all the ripple effects of a change

Secondary audience: solo developers or small teams working on projects with public-facing documentation or strict quality requirements (e.g., regulated industries).

## Current Alternatives

| Alternative | Why it's insufficient |
|---|---|
| **Manual PR review** | Inconsistent — reviewers forget to check docs, changelogs, and other derived artifacts. Creates bottlenecks as senior devs spend time on mechanical checks instead of architectural review. |
| **PR checklists/templates** | Checkbox theater — people check "docs updated" without actually updating docs. No enforcement mechanism. |
| **Nothing (most common)** | Issues accumulate silently. Nobody notices until a user files a bug about wrong documentation or a new hire is confused by stale guides. |
| **Custom regex/keyword scripts** | Brittle, context-free. Can check "did a file change?" but can't check "does this doc still make sense given what changed?" |
| **LLM code review tools (CodeRabbit, etc.)** | Read-only (comment but don't fix), not customizable in plain English, only run at PR time, and require significant setup. |

## Proposed Solution

A CLI tool that watches a local git repository and runs user-configured LLM agents on each new commit. The tool is an **orchestration layer** — it detects commits, extracts diffs, enforces permissions, and delegates to agentic coding tools (Claude Code at launch, with Codex CLI and Copilot CLI planned) that handle codebase exploration and changes. The core loop is:

1. **Detect** a new commit in the watched repo (any branch)
2. **Diff** the commit to understand what changed
3. **Dispatch** one or more user-defined agents to an agentic backend with the diff and appropriate permissions
4. **Act** — depending on the agent's permission level, either report findings, propose changes for review, or commit fixes directly

### Key Design Principles

- **Agents are defined in plain English.** Users write prompts like "Check if any API endpoint changes are reflected in the docs/ folder. If not, update the docs to match." No DSL, no rule syntax.
- **Agents can take action, not just observe.** With appropriate permissions, an agent can commit fixes directly (e.g., updating a doc, adding a changelog entry). This is the core differentiator from read-only tools.
- **Three-level trust model.** Each agent operates at one of three permission levels: report only (`can_commit: false`), propose for review (`can_commit: prompt`), or commit directly (`can_commit: true`). Users graduate agents through these levels as trust builds.
- **Agentic backends do the heavy lifting.** The watcher doesn't build its own LLM integration or context-gathering logic. It delegates to tools like Claude Code, which already know how to explore codebases, follow imports, and make informed changes. Agents can read anything in the repo; only writes are restricted.
- **Thin wrapper architecture.** The integration between the watcher and each backend is a thin wrapper that passes the prompt, diff, and permissions. This keeps the codebase simple and makes adding new backends (Codex, Copilot CLI) straightforward — each new backend is just a new wrapper implementing the same minimal interface.
- **Low setup friction.** An interactive setup wizard guides first-time users: pick what you want to watch for, configure permissions, and start running. Aim for a working setup in under 5 minutes.

### Configuration

```yaml
agents:
  - name: docs-sync
    prompt: |
      Check if code changes affect any documented behavior.
      If docs are stale, update them to match the new code.
    scan_prompt: |
      Audit all documentation against the current codebase.
      Identify any docs that don't accurately reflect actual behavior
      and update them.
    backend: claude-code
    watch:
      - "src/**"
    can_edit:
      - "docs/**"
    can_commit: prompt
    throttle: debounce  # default

  - name: changelog
    prompt: |
      If this commit adds a feature or fixes a bug,
      add an entry to CHANGELOG.md under the Unreleased section.
    backend: claude-code
    watch:
      - "src/**"
    can_edit:
      - "CHANGELOG.md"
    can_commit: true
    throttle:
      strategy: debounce
      wait: 120s  # batch more aggressively

  - name: security-review
    prompt: |
      Review this diff for common security issues:
      SQL injection, XSS, hardcoded secrets, etc.
      Report findings but do not modify any files.
    backend: claude-code
    watch:
      - "**"
    can_edit: []
    can_commit: false
    throttle: every-commit  # security checks on every commit
```

**Configuration fields:**

- **`name`** — Identifier for the agent. Used in commit prefixes, TUI filtering, and logs.
- **`prompt`** — Plain-English instructions for what the agent should check or do when triggered by a commit.
- **`scan_prompt`** — (Optional) Separate instructions for when the agent runs in scan mode (`watcher scan`), where there's no specific diff to react to. Agents without a `scan_prompt` are skipped during scans.
- **`backend`** — Which agentic tool to use. V1 supports `claude-code`. Codex CLI and Copilot CLI are planned.
- **`watch`** — Glob patterns defining which file changes trigger this agent.
- **`can_edit`** — Glob patterns defining which files the agent is allowed to modify. Empty array means read-only.
- **`can_commit`** — Permission level: `false` = report only, `prompt` = propose changes for review in the TUI, `true` = commit directly.
- **`throttle`** — How the agent handles rapid successive commits. `debounce` (default) waits 30 seconds of quiet then runs against the accumulated diff. `every-commit` runs on each commit individually. Debounce wait time is configurable.

### Agent Commits in Git History

When an agent commits (either directly via `can_commit: true` or after approval via `can_commit: prompt`), the commit is a **separate commit** with a `[watcher]` prefix in the message. For example:

```
[watcher][docs-sync] Update API docs to reflect new auth parameter
```

This approach prioritizes transparency. Agent commits are visible in `git log`, easy to filter with `git log --grep="\[watcher\]"`, and trivially revertable with `git revert`. History may be squashed before merge at the team's discretion using their normal workflow.

**Conflict handling:** If a developer's next commit conflicts with a preceding agent commit, the watcher drops its commit and re-runs the agent against the new state. The agent's job is to reflect the current reality of the code, so re-running always produces a more accurate result than attempting to rebase or merge. This also means the watcher never leaves the repo in a conflicted state.

### Review TUI

For agents with `can_commit: prompt`, the watcher includes a terminal user interface for reviewing proposed changes. The TUI provides:

- **Agent reasoning** — The agent's explanation of what it found and why it's proposing a change. This is the primary review signal; it tells the user whether the agent understood the situation correctly.
- **Standard diff output** — Proposed file changes, viewable inline or piped to the user's preferred diff tool.
- **Approve / reject / skip** — Simple keybindings to act on each proposal.
- **Log viewer** — Filterable history of all agent runs, organized by agent name and time. Shows what ran, what it found, and what action was taken.

The TUI is intentionally minimal — closer to a pager than a full application. Developers already know how to read diffs; the TUI's job is to surface the agent's reasoning and make approval fast.

### Watcher Lifecycle

The watcher runs as a **background daemon**. `watcher start` daemonizes the process, `watcher stop` kills it. The daemon survives terminal closure and continues running through normal development sessions.

**State persistence:** The watcher stores its state (last-seen commit SHA per branch, pending proposals) in `.watcher/state` within the repo. This enables:

- **Auto-resume after restart.** When the daemon restarts (after machine sleep, reboot, or crash), it picks up from the last-seen commit and processes any commits that were made while it was stopped. The debounce logic naturally batches missed commits, so catching up doesn't mean firing one agent run per missed commit.
- **Clean shutdown.** `watcher stop` saves state before exiting so nothing is lost.

### CLI Commands

- **`watcher init`** — Interactive setup wizard. Asks what the user wants to watch for, generates the config file, validates backend access.
- **`watcher start`** — Starts the daemon. Begins watching the repo for new commits across all branches.
- **`watcher stop`** — Stops the daemon gracefully, saving state.
- **`watcher scan`** — Runs all agents that have a `scan_prompt` against the current repository state without requiring a new commit. Useful for first-time setup (immediate value on an existing repo), after large merges, or before releases. Agents without a `scan_prompt` are skipped.
- **`watcher status`** — Shows whether the daemon is running, which agents are configured, their permission levels, and recent activity.

### First-Run Experience

1. Install the tool (npm, brew, or binary)
2. Run `watcher init` in a repo
3. Interactive wizard asks: "What would you like to watch for?" with preset options (docs sync, changelog, security review, custom)
4. Wizard generates the config file and validates Claude Code access
5. Optionally run `watcher scan` to analyze the current repo state and get immediate results
6. Run `watcher start` — the daemon begins watching and the TUI provides feedback

## Success Criteria

Success should be evaluated through observable outcomes verifiable in demos, user testing, and early adopter feedback:

- **Immediate value:** A user can install the tool, run `watcher scan`, and receive useful, accurate output within 5 minutes on a repo with known issues (stale docs, missing changelog entries).
- **Agent accuracy:** The default docs-sync agent produces a correct update when run against a repo where code has changed but docs haven't been updated. The security-review agent flags a known vulnerability in a test diff.
- **Trust graduation:** Early users who start with `can_commit: prompt` eventually move at least one agent to `can_commit: true` after seeing consistent quality in proposals.
- **Sustained use:** After initial setup, users keep the watcher running as part of their daily workflow rather than disabling it after the first week.
- **Review efficiency:** Teams report spending less review time on mechanical checks (docs accuracy, changelog completeness), freeing reviewers for architectural and design feedback.
- **Community signal:** Users begin sharing agent configurations, indicating the tool is flexible enough to be adapted to diverse workflows.

## Non-Goals (v1)

- **PR/GitHub integration.** V1 is local-only. No commenting on PRs, no GitHub App, no webhooks.
- **Multi-repo or remote watching.** V1 watches a single local repository.
- **Agent-to-agent coordination.** Each agent runs independently. No chaining, no shared state, no dependencies between agents.
- **Telemetry or usage analytics.** No tracking. The tool logs locally for the TUI and debugging; no data leaves the user's machine.
- **Cost management.** No built-in cost tracking, budgets, or token limits. Users manage costs through their backend tool's own dashboards.
- **Non-interactive init.** V1 only supports the interactive wizard for `watcher init`. Presets and scripted setup may be added later.
- **VS Code extension.** The TUI is the sole review interface in v1. A VS Code extension is a planned fast-follow once the TUI workflow is validated.
- **Multiple backends.** V1 ships with Claude Code only. The thin wrapper architecture is designed to make adding Codex CLI and Copilot CLI straightforward once the core product is validated.
- **Structured feedback loop.** When an agent produces bad output, users refine the prompt manually. No automated feedback mechanism, rejection tracking, or prompt auto-tuning in v1.

## Future Considerations

These items are explicitly out of scope for v1 but are anticipated for future versions:

- **Additional backends:** Codex CLI, Copilot CLI, and potentially other agentic tools. The thin wrapper architecture is designed for this.
- **VS Code extension:** A richer review interface with inline diff viewing, one-click approvals, and integrated agent reasoning.
- **PR integration:** Agents that run on PR creation and post findings as review comments.
- **Cost visibility:** Per-run cost estimates, token budgets per agent, and cost alerts.
- **Non-interactive setup:** `watcher init --preset docs-sync` for scripted and CI environments.
- **Agent prompt refinement tools:** Structured ways to improve agent behavior based on approval/rejection patterns.