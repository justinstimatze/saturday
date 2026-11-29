# Changelog

Saturday had milestone labels (V0.2.x, V0.3.1) in `ROADMAP.md` before it had
git tags. v0.4.0 is the first tag and covers everything since V0.3.1
(2026-07-14).

## Unreleased

### saturday-cockpit

- `stop <slot|name|%pane>` stops that one pane and drops its manifest row.
  Before, `stop` ignored any argument and killed the whole cockpit. More than
  one argument is a usage error; it refuses the pane it runs in, a pellicle
  pane (its strip has no link back) and the last pane.
- `add --resume <name>` on a slot whose claude exited or dropped to a shell
  respawns that pane in place on the session it last held. Before, that
  session counted as taken by its own dead pane, so the resume opened a new
  slot on an older transcript. Launch notes now show the transcript's date.
- The manifest keeps a dead pane's last session id instead of falling back
  to the id it was launched with (none, for a fresh launch).
- A dead pane's empty working directory no longer shifts the other columns
  of the pane listing, which had hidden its title and kind.

- `restart <slot> <flags>` merges claude flags into a pane's command, e.g.
  `restart 2 --dangerously-skip-permissions` or `restart 2 --model opus`. A
  flag the pane already has is replaced with its value, and the result is
  kept for later restarts and a bare `--resume` restore.
- A session resumed by id (`--resume`, a bare `--resume` restore, or
  `restart`) now starts on a kick-off message instead of an empty prompt.
  It says the old process's background tasks, Monitor watches and message
  waits (dispatch-wait) are gone, and asks the session to re-arm them and
  carry on. Before this, a resumed session sat idle until someone typed.
  `COCKPIT_RESUME_PROMPT` replaces the text; empty turns it off.
- Panes start with Claude Code's low-memory reap of idle background shells
  turned off. The reap mostly killed a parked pane's message wait
  (dispatch-wait), which left that session deaf until someone typed, and
  Claude Code can't exempt one command. Idle dev servers and log tails now
  survive memory pressure too. `COCKPIT_KEEP_BG_SHELLS=0` keeps the reap.
- Before a resume, a transcript of 200 MB or more is archived whole
  (zstd, under the project's `archive/`) and cut to what the resume reads:
  everything from the last compaction on, plus the newest title, name and
  mode records. Claude Code reads the whole file on resume, so a weeks-old
  session of several GB showed a blank screen or ran the host out of
  memory. The new `saturday-transcript-rotate` does the cut and refuses a
  session that is live in any process or was written in the last two
  minutes. `COCKPIT_ROTATE_MB` sets the threshold; 0 turns it off.
- `restart` of a pane whose transcript is over the threshold now rotates it
  too. The old process still holds the session when `restart` runs, so the
  respawned pane waits until the transcript has gone unwritten for two
  minutes, rotates it, then resumes. A pane under the threshold restarts as
  fast as before.
- `saturday-transcript-rotate -sweep` rotates every top-level transcript
  under `~/.claude/projects` of 200 MB or more that no process holds and
  nobody has written for a day (`-min-mb`, `-idle`), so a session resumed
  with a plain `claude --resume` is small too. `make install-timer` installs
  it with a daily user timer (deploy/systemd/). It refuses every rotation
  when Claude Code's per-process records stop naming a session, since then no
  session's liveness can be read.

### saturday-voice

- Quick-ack clips are saved to disk after their first synthesis and
  reloaded on later starts (`--ack-cache`, default
  `~/.cache/saturday/voice-acks`; empty turns it off). The TTS container
  scales to zero when idle, so each restart used to wait on a cold
  synthesis of all five phrases. The cache key covers the TTS URL, voice
  and phrase, so changing any of them re-synthesizes that clip.

### saturday-cockpit (more)

- Panes that need you are marked on their border, and the status line
  lists them (`●5 ?11`): `?` a dialog, `●` claude stopped at its prompt,
  `*` frozen, `x` dead. `saturday-cockpit attention` computes it, and the
  status line runs that every `status-interval`. Activity comes from
  `gantline`, which reads the pane's screen, because Claude Code's session
  record says busy for a pane sitting at an empty prompt.
  `COCKPIT_ATTENTION=0` leaves the status line alone. An `m` is added for
  a pane whose session has unread dispatch mail and no message watch
  armed, so nothing will wake it for that mail. That needs MCP Dispatch's
  `dispatch-status` on PATH (or `COCKPIT_DISPATCH_STATUS`).
- `status` shows `frozen` for a pane whose cgroup is paused, as a memory
  protector such as pressured does under pressure. It reads the scope's
  `cgroup.events`, so it reports a freeze that has taken effect.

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
