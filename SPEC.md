# Saturday: harness adapters and model routing

Round 1 of leap-spec finished on 2026-11-28. Three cold agents wrote the source drafts (no stance, weekend build, protocol-first platform). The round produced one spec for five modules; on 2026-11-29 it was split so each part lives with the code it describes. This file keeps what Saturday itself consumes: the `Harness` interface, its adapters, mayor routing, the voice path and panes. `delegate` (the capped Vibe runner) and the `isthmus` bundles have their own spec in the `delegate` repo. The hook translator planned here as `hookbridge` folds into [stull](https://github.com/justinstimatze/stull), which already decodes Claude Code and Antigravity hook payloads onto one canonical event.

## Modules

| # | module | job | needs a mic or tmux | useful alone |
| --- | --- | --- | --- | --- |
| 1 | `delegate` | Runs Vibe in a throwaway git worktree with price and turn caps and a spend ledger; spec in its own repo | no | yes, callable from Claude Code as a tool |
| 2 | ~~`gateway-profiles`~~ | Cut 2026-11-29; see Declined. Module numbers are kept so references stay stable. | — | — |
| 3 | ~~`hookbridge`~~ | Folded into stull as further targets | — | — |
| 4 | Saturday | `Harness` interface, Claude, Vibe and omp adapters, mayor routing, voice front end, phone relay | yes for the voice path | the existing product |
| 5 | `isthmus` bundles | Installs the modules and their configs on a laptop or a cloud box; spec in the `delegate` repo | no | yes |

Build order: `delegate`, then stull's further targets, then the Saturday refactor, then omp and the isthmus bundles. The mayor's choices are Opus and Vibe.

## Existing projects

Found on 2026-11-28 from web search, Hacker News and GitHub metadata. Maintenance dates and licences are from the GitHub API; the behaviour notes come from READMEs and, for Agent of Empires and `vibe-acp`, from running them. None of this has been ruled on, so the module list above stands until it is.

| covers | project | licence, last push | what was checked |
| --- | --- | --- | --- |
| Sessions, worktrees, phone and web view, 17 agent CLIs including Vibe, omp and Antigravity | [Agent of Empires](https://github.com/agent-of-empires/agent-of-empires) | MIT, 2026-11-28 | Installed v1.26.0. Ran Vibe in a worktree through its structured view, which fixed the test repo. Reports no cost or token data and has no price or turn cap. Its `aoe hooks` command was not run. |
| Model routing behind Claude Code | [claude-code-router](https://github.com/musistudio/claude-code-router), LiteLLM | MIT, 2026-11-21 | README only. Routes by background, think and long-context. |
| Per-request model choice | [Weave Router](https://github.com/workweave/router) | Apache-2.0, 2026-11-28 | README only. Chooses a model per request, which the author ruled out, and its default setup is hosted. |
| Hooks across harnesses | [agenthooks](https://pkg.go.dev/github.com/speakeasy-api/agenthooks) (Go), Apache agent-guard, Clash | MIT (agenthooks), 2026-11-18 | Search snippets only. agenthooks has 9 stars. |
| Multi-agent supervision over CLIs | Composio Agent Orchestrator, AWS CLI Agent Orchestrator, Superset, Emdash | Apache-2.0 or MIT, all pushed within a week | Search snippets and metadata only. |
| Excluded | claude-squad | AGPL-3.0 | Conflicts with how the author ships. |

Reading of the table, still a guess: module 3 would shrink to a configuration of an existing project (agenthooks), and module 1 and the spend ledger stay ours because no project found meters a subscription allowance. Agent of Empires could supply the session, worktree and phone layer that module 4 planned to build.

### What ACP adds

The Agent Client Protocol is JSON-RPC 2.0 over stdin and stdout between a client and a coding agent: `initialize`, `session/new`, `session/prompt`, `session/update` notifications, `session/request_permission` and `session/cancel`. A probe client run against `vibe-acp` on 2026-11-28 got these measured results:

- The `session/prompt` result returned `stopReason` and a `usage` block (49,698 input, 275 output and 40,960 cached-read tokens for one fix), and the stream carried 13 `usage_update` notifications, so spend is readable during a run and a client can cancel on its own price cap.
- `session/new` reported the model as `mistral-large-4-0` with `thinking: high`, which answers which model Vibe uses.
- ACP carries no hooks. Claude Code's hooks still run only inside Claude Code.
- Claude Code is not a native ACP agent as far as the search found. A third-party bridge wraps `claude -p --output-format stream-json`, and its README warns that setting an API key variable moves billing off the subscription.

Screen driving (gantline) stays the fallback for agents without ACP and for a session controlling its own pane. Each such agent needs its own screen captures first. A first attempt to record interactive Vibe lost its prompt because `pane-say` typed while Vibe still showed "Initializing…".

## Laws

Enforced: 1 of 2. An unchecked law is a sentence; nothing fails when code breaks it. A law counts as enforced only once a test or check named next to it runs and fails on a violation.

- LAW (enforced, partly: `var _ Harness = (*ACP)(nil)` in `harness/acp.go` fails the build if the ACP adapter stops satisfying the interface, and `saturday` links it in-process; a second adapter or a separate adapter process is not checked): The adapter layer is an in-process Go `Harness` interface inside the Saturday binary. Separate adapter processes speaking ACP or a published protocol are a later option that the interface must keep open.
- LAW (unchecked): No task changes harness or model without the user's yes. When the weekly Opus allowance runs low, the mayor proposes a harness and model for each new task, with its reason and expected cost, by voice or text, and waits for an answer. A task already running is never moved. There is no automatic fallback order. The mayor is general-purpose and carries no logic specific to any one project. A spoken override always wins.

## Declined

- A fixed fallback order (Opus, then Claude Code on Neon via the gateway, then Vibe) that the mayor applies on its own and only announces — killed 2026-11-29: the user picks the switch at the time, so no fallback surprises them.
- `gateway-profiles` (LiteLLM or claude-code-router in front of Claude Code for Neon or Mistral) — killed 2026-11-29: with Neon gone it only duplicated Vibe's access to Mistral, minus prompt caching. Retention guesses 6 and 7 moved under Standing guesses, providers.

## Standing guesses

Each of these is unreviewed and still a guess. Numbers are kept from the pre-split spec.

### providers

6. Retention is attested by hand in `providers.toml`, with `zdr`, `trains_on_data` and a source URL per provider. Unverified providers are blocked, and nothing is inferred.
7. Sessions tagged `sensitive` (production user content) may only use providers with a verified entry.

### Saturday

10. Canonical event schema with a fixed state machine (`idle`, `working`, `waiting_permission`, `waiting_input`, `dead`). The 200ms JSONL poll becomes a detail of the Claude adapter. *Realized for ACP agents in `harness/` (2026-12-18): `Harness`, `Event`, `State`, `Usage`; the Claude adapter is still to do.*
11. The Claude adapter lands first as a pure refactor with a recorded-transcript replay test and no behaviour change.
12. The omp adapter is pane-based, uses omp-hooks-plus to feed Claude-style hooks into `hookbridge`, and probes which events it delivers at startup.
13. The voice front end is unchanged and blind to which harness answers. The phone relay carries canonical events with a harness label.
14. Session registry lives in SQLite at `~/.local/state/saturday/sessions.db`. If Agent of Empires is adopted, its daemon API holds the session registry instead and this guess drops.
16. Saturday adapters speak ACP where the agent offers it (Vibe and Antigravity now; Claude Code through a bridge; opencode and pi per their docs) and use gantline-style screen driving for the rest. This keeps the in-process `Harness` interface from the law above and puts an ACP client behind it. *Realized for Antigravity and Vibe in `harness/` (2026-12-18): an ACP adapter on coder/acp-go-sdk and `saturday harness run|send|status|cancel|watch`, live-verified against `agy acp` 1.6.0 (see `harness/README.md`). Not yet: Claude Code, mayor routing through the interface, the session registry (item 14).*
17. Agent of Empires supplies sessions, worktrees and the phone and web view, and Saturday drives it through `aoe send` or its HTTP API. `delegate` stays the capped, priced runner for Vibe. `aoe hooks approve` adds AoE's own entries beside existing ones in every agent's config (for Claude, a SessionStart hook that records the session id and PreToolUse/Stop hooks that write a status), for every session, including those outside AoE; its ACP structured view needs none of them.
18. gantline gets a profile per non-Claude agent, each with its own screen fingerprints verified against real captures and its own event source (hooks where the agent has them, otherwise screen and session files). Vibe's profile is lower priority than the ACP client; Antigravity gets no driving profile: agents reach it through `agy acp` or `agy -p` (see the terms note under Interest noted). *The ACP route is built: `saturday harness run --agent agy` keeps one persistent agy session per workstream and takes injections on a local socket, so agents never type into a pane.*

## Interest noted, not ruled

- Boundary-level hook emulation for Vibe, and a published adapter protocol (the "Tether" draft with a conformance suite). The author is interested and wants the in-process interface first.
- Saturday holds interactive Antigravity and Vibe panes, opened per project. Vibe panes may be driven by Saturday like Claude panes (Mistral's terms bar only offering Vibe to third parties).
- Antigravity's terms (section 6, and the FAQ, as revised around 2026-12-01) permit running the unmodified agy harness through its supported interfaces: wrapped in a third-party UI over ACP, called as a tool or subagent from another harness, or headless with `agy -p`. They still bar using agy's credentials or OAuth tokens in third-party software, modifying or bypassing the runtime, using agy as a raw model proxy for another agent loop, and sharing one plan's entitlements. A violation suspends Antigravity access only. So the mayor or `delegate` may hand a task to agy through `agy acp` or `agy -p`, under the same propose-and-confirm law as any other harness.
- An interactive agy pane still takes input only from the user: their own typing, or verbatim dictation that the user submits by saying "send". Screen-driving a pane isn't among the interfaces the terms list, so agents reach agy through ACP or headless mode, never by typing into its pane.

## Rounds

| round | guesses flagged | shown | confirmed | corrected | killed | author minutes |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 18 | 4 | 3 | 1 | 0 | n/a |

Round 1 counts cover the whole spec before the split.
