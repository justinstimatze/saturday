# Changelog

Saturday had milestone labels (V0.2.x, V0.3.1) in `ROADMAP.md` before it had
git tags. v0.4.0 is the first tag and covers everything since V0.3.1
(2026-07-14).

## Unreleased

### Voice injection

- An utterance goes to the pane running the session it was routed to. Before,
  the pane was picked by working directory, so with two sessions in one
  directory it could be typed into the wrong one, and a session whose shell had
  changed directory wasn't found at all. A pane whose claude is suspended, or
  whose session record can't be trusted, is left alone.
- An utterance sent while the session is busy gets its spoken completion
  report. Claude Code records a queued prompt differently, and the tracker
  never saw it.
- The router and expander see the last thing you said as the last user turn,
  including a queued prompt. Before, it was often a compaction summary, a hook's
  output or a background task notice.
- The watcher no longer loses a transcript line that was half written when it
  looked.

### harness (new)

- `harness/`: the in-process `Harness` interface (inject, observe normalized
  idle/working/waiting_permission/waiting_input/dead events, usage, cancel) and
  an ACP adapter on coder/acp-go-sdk. `saturday harness run --agent agy` keeps
  one persistent `agy acp` session as a workstream, streams it, logs JSONL
  events, takes prompts from stdin or a local socket (`harness send`, `status`,
  `cancel`, `watch`), passes MCP servers per session (so a session can join the
  dispatch fleet) and answers permission requests conservatively: writes
  outside the session directory are denied. See `harness/README.md`.

### saturday-cockpit

- `COCKPIT_STATUS_EXTRA`, if set to a command, puts that command's one-line output
  at the start of the status bar's right side, refreshed with the rest of it.
- `Alt+n` (the letter), or `saturday-cockpit next`, jumps to the next pane
  with a question, else to the one that finished longest ago.
- `●` stays until you select the pane or it works again. Before, it went a
  minute after the turn ended. `?` also covers a question with no dialog on
  screen.
- `add` leaves focus and zoom on the pane you're in (tmux backend).
- Starting with no terminal attached (from a service, a script or another
  Claude Code session) now works: the window is 240x70 instead of 80x24
  (`COCKPIT_SIZE`), the tmux server gets a systemd scope of its own instead of
  dying with the caller's unit, and the calling session's own variables no
  longer reach the panes, which made them look headless. `add` also grows a
  small cockpit nobody is attached to, and clears those variables from a
  server that already has them. At a terminal nothing changes.
- `--prompt "text"` sends a new pane its first message and `--dispatch-name
  NAME` sets its MCP Dispatch agent name, at launch or with `add`. The name is
  kept across `restart` and `--resume`.
- `status` shows `idle` for a pane whose only background shell is a dispatch
  message watch, and `background-job` for one with anything else running.
  Both used to show `shell`.
- `add --resume <name>` refuses when that pane is still running. It used to
  open a second pane on an older session from the same dir.

### Removed

- `saturday-backend` (the Google Drive voice-notes relay) and the stack's Drive
  leg (`DRIVE_FOLDER_ID`, `BACKEND_POLL_INTERVAL`). Claude Duet now lists and
  messages Remote Control sessions by name, which replaces the relay.

## v0.5.0 — 2026-11-29

### saturday-cockpit

- Panes that need you are marked on their border, and the status line lists
  them (`●5 ?11`): `?` a dialog, `●` claude stopped at its prompt, `*`
  frozen, `x` dead, plus `m` for unread dispatch mail with no message watch
  to wake for it. `saturday-cockpit attention` computes the marks; activity
  needs `gantline`, the mail mark needs MCP Dispatch's `dispatch-status` on
  PATH. `COCKPIT_ATTENTION=0` leaves the status line alone. `status` also
  shows `frozen`.
- Before a resume, a transcript of 200 MB or more is archived whole (zstd,
  under the project's `archive/`) and cut to what the resume reads. Before, a
  multi-GB session showed a blank screen or ran the host out of memory. This
  covers `add --resume`, a session id in `CLAUDE_CMD`, and `restart`, which
  waits for the old process to stop writing first. `COCKPIT_ROTATE_MB` sets
  the threshold; 0 turns it off.
- New `saturday-transcript-rotate`, which does the cut and refuses a session
  that is live or was written in the last two minutes. `-sweep` rotates
  every large, idle transcript, and `make install-timer` runs that daily.
- `stop <slot|name|%pane>` stops one pane and drops its manifest row. Before,
  `stop` ignored its argument and killed the whole cockpit.
- `restart <slot> <flags>` merges claude flags into a pane's command, e.g.
  `restart 2 --model opus`, and keeps them for later restarts.
- A resumed session starts on a kick-off message saying its background
  tasks, Monitor watches and message waits are gone and should be re-armed.
  Before, it sat idle until someone typed. `COCKPIT_RESUME_PROMPT` replaces
  the text; empty turns it off.
- Panes start with Claude Code's low-memory reap of idle background shells
  turned off, so a parked pane's message wait survives memory pressure.
  `COCKPIT_KEEP_BG_SHELLS=0` keeps the reap.
- Fixes: `add --resume <name>` on a dead slot respawns it in place on its
  last session instead of opening a new slot on an older transcript, and
  `add`'s summary names a session passed in `CLAUDE_CMD` instead of calling
  it a fresh session.

### Models

- The router, classifier, summarizer, session-arc summary and ask-mode
  replies run on Claude Haiku 5.5, with thinking off. On the router eval it
  scored 29/30 against Haiku 4.5's 26-27, at about half the latency per call.
  The expander stays on Sonnet 4.6.
- Response caches are keyed by model, so answers cached under one model are
  never served for another.
- The evals compare models: `--expander-model` on the expander backtest,
  `--model` on the router backtest.

### saturday-voice

- Quick-ack clips are saved to disk after their first synthesis and reloaded
  on later starts (`--ack-cache`, default `~/.cache/saturday/voice-acks`;
  empty turns it off). Before, every restart waited on synthesizing all five.

## v0.4.0 — 2026-09-29

### saturday-cockpit (new)

A tmux launcher that runs one `claude` per project in a tiled grid, for
driving several sessions from one screen.

- `saturday-cockpit <dir> ...` builds the grid, and `add` grows it. Every
  pane gets a slot, which Alt+1..9 (and Alt+letter past 9) jumps to and
  zooms. Alt+0 returns to the overview.
- `--resume` resumes each dir's last session without the picker. It finds
  dirs with dots and other punctuation in their names, and aborts before
  building anything if a dir has no session (`--allow-fresh` opts back in).
  It never picks a session another pane already holds.
- A pane manifest (`~/.local/state/saturday-cockpit/<session>.tsv`) records
  each pane's dir, flags, title and session. That makes these work:
  - panes addressable by name (`--resume docs`);
  - launch flags remembered across a cold restart;
  - a bare `saturday-cockpit --resume` restoring the whole last cockpit.
- `status` lists slot, name, state (busy, idle, suspended, dead), dir and
  session per pane.
- `restart [slot|name]` respawns a pane's claude in place on the same
  session, including the pane running the command. `wake` un-suspends a
  pane after ctrl+z, and so does the Alt+N jump to it.
- `watch -- <cmd>` adds a non-claude pane (a log tail, a live view)
  without moving focus.
- `bin/saturday-cockpit-term` opens the cockpit in a terminal window of
  its own, for callers that have none.
- Other additions:
  - `--title` names a pane;
  - `--remote-control` passes through to claude;
  - `--pellicle` adds a status-strip pane pair;
  - `--boot` plays an opt-in staggered "boot ritual" reveal on launch.
- `COCKPIT_BACKEND=ttmux` drives [statico/ttmux](https://github.com/statico/ttmux)
  instead of tmux. It's opt-in, and was last checked against ttmux v0.6.4.
  `restart`, `wake`, `watch` and `--boot` need tmux.

### saturday-stage (new)

- A window-choreography sidecar that mayor drives: it zooms or tiles the
  cockpit toward the pane being talked about, with grid-aware emphasis and
  a smoothed resize tween.

### Voice

- `saturday-voice`: realtime voice against a hosted `moshi-server`
  (Modal or Runpod). It streams TTS, and preemptive generation starts
  replying at a suspected pause instead of a confirmed one.
- Fixes for cold-start UX, the onset click and output headroom. A content
  gate, a quick-acknowledgement pool, and clarifying questions in the
  orchestrator.
- Spoken output is scored against the persona's voice rules (cope-gate),
  and the persona prompt carries a curated list of verbal tics to avoid.

### saturday-backend (new)

- Relays session state through Google Drive and writes back a session
  inventory. The stack skips it cleanly when `DRIVE_FOLDER_ID` is unset.

### Stack and tooling

- `saturday-stack` brings up stage, guards against a duplicate headless
  launch, and has `doctor` check the client-detached hook and the audio
  pidfile.
- `saturday-mayor` hook and state sockets are owner-only.
- The pre-commit hook runs shellcheck and the cockpit's fixture tests. It
  refuses a staged line or commit message that carries a local home path.
- The README install section is now one walkthrough.
