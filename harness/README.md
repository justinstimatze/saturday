# harness

Saturday's in-process adapter layer. `Harness` (harness.go) is the one
interface the rest of Saturday programs against: `Inject` text into a
session, `Observe` normalized events (state `idle`, `working`,
`waiting_permission`, `waiting_input`, `dead`; text, tool, permission, usage,
stop), read `Usage`, `Cancel`. `ACP` (acp.go) implements it for any agent that
speaks the Agent Client Protocol over stdio, on the
[coder/acp-go-sdk](https://github.com/coder/acp-go-sdk) client (Apache-2.0).

One long-lived session is one workstream: prompts queue and run in order in
the same agent session, so later prompts see earlier results.

## The CLI

```
make build                      # writes bin/saturday
saturday harness run  --agent agy --cwd DIR [--session-name N] [flags]
saturday harness send [--name N] [--wait] TEXT...     # "-" reads stdin
saturday harness status | cancel | watch [--name N]
```

`run` starts the agent (`agy acp --sandbox` for `--agent agy`, `vibe-acp` for
`--agent vibe`, anything else via `--agent-cmd`), opens a session in `--cwd`,
streams the agent's text and tool activity to stdout, writes every event as a
JSON line to `$XDG_STATE_HOME/saturday/harness/<name>.jsonl`, and serves a
control socket at `$XDG_RUNTIME_DIR/saturday/harness/<name>.sock` (mode 0600).
Prompts come from stdin (one per line; `/cancel`, `/status`), from `--prompt`,
and from `saturday harness send`, which any other tool can call. `send --wait`
streams the turn and returns when it stops. With `--exit-on-eof`, `run` exits
after stdin closes and its prompts finish; without it the session stays up
until SIGINT/SIGTERM or the agent dies (exit status 1).

Useful flags: `--model` (a value the agent offers; the offered list is printed
at start), `--mcp-config FILE` (`.mcp.json` shape), `--system-append TEXT|@FILE`
(appended to the agent's system prompt; Antigravity extension), `--thoughts`.

### Permissions

`--permissions cwd` (default): reads, searches and fetches are approved; edits,
deletes and moves are approved only when every path they name is inside `--cwd`
or an `--allow-write DIR` (symlinks resolved, `..` and `~` rejected, a write
with no visible path rejected); command execution and MCP tool calls are
approved unless `--deny-exec`, because a command line cannot be path-checked
(agy's own `--sandbox` bounds it); mode switches are rejected. `deny` rejects
everything, `allow` approves everything. "Always allow" options are never
chosen. Every request and verdict is an event, so a watcher sees it.

## Giving a session the fleet (dispatch)

Antigravity takes MCP servers per session in ACP `session/new`, so nothing
global needs editing. Write a file in `.mcp.json` shape with the same command
Claude Code uses for the dispatch server, and give the session its own agent id
through the server's environment:

```json
{"mcpServers": {"dispatch": {
  "command": "<path of the dispatch launcher>",
  "args": [],
  "env": {"MCP_DISPATCH_AGENT_ID": "<agent-id>"}}}}
```

`claude mcp get dispatch` prints the command. Pass the file with
`--mcp-config`. Dispatch tools then appear in the session as MCP tools
(verified: a session reported its configured agent id from `who`). Do not use
`--deny-exec` with a dispatch session: agy asks permission for MCP tool calls
with the `execute` kind.

Instructions come from `AGENTS.md` or `CLAUDE.md` in `--cwd` (agy looks for
both), from the user-level `~/.gemini/AGENTS.md`, and from `--system-append`.
The user-level file is a rulebook for one-shot delegated workers; a
long-running workstream should say what it is in its project `AGENTS.md` or
`--system-append`, which is the later and more specific text.

## In a cockpit pane

```
saturday-cockpit watch --name NAME --dir DIR -- \
  saturday harness run --agent agy --cwd DIR --session-name NAME [--mcp-config FILE]
```

The pane is the session's live log. Nothing types into it: agents and mayor
inject with `saturday harness send --name NAME`, and anyone can attach another
read-only view with `saturday harness watch --name NAME`.

## Terms

Antigravity's terms allow reaching the unmodified agy harness through `agy acp`
or `agy -p` on the user's own login. This code does neither of what they bar:
it never reads or uses agy's credentials or tokens, never types into an agy
pane, and does not use agy as a raw model proxy for another agent loop; agy
runs its own tools and loop. Do not point several people at one subscription.

## Tests

`go test ./...` runs against a fake ACP agent (the test binary re-executed):
initialize, session/new, prompt streaming, persistence across prompts,
model selection, permission policy end to end, cancel, dead agent, control
socket.
