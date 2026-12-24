# Saturday — bin/

Helper executables for the Saturday voice loop.

## Quick start

Two commands, in this order:

```bash
saturday-stack                                   # watcher, mayor, audio, stage — headless legs + panes
saturday-cockpit ~/Documents/spar ~/Documents/whatever   # your project panes, whichever you want open today
```

`saturday-stack` first: it brings up everything that has to already be
running before a session is useful (watcher, `saturday-stage`). `saturday-cockpit` second, for whichever project
panes you actually want today — deliberately a separate step rather than
a fixed list, since that list changes daily. Re-run either command any
time; both attach to what's already running instead of duplicating it.

## `saturday-claude`

Bash wrapper that starts (or attaches to) a tmux session running `claude`
in the current directory's project. All arguments forward to `claude`.

```bash
saturday-claude                       # fresh interactive claude in tmux
saturday-claude --resume <sid>        # resume a specific session, in tmux
saturday-claude --model opus          # any flag claude accepts
```

Project = `$PWD`. Tmux session name = `cc-<basename PWD>`. Re-running
from the same directory attaches the existing session if alive.

**Why:** Saturday's voice loop sends keystrokes via `tmux send-keys` into
the live pane running `claude` (V0.1.5 primary inject path in
`saturday-mayor`). Mayor finds the right pane by descending each tmux
pane's `/proc` tree to locate a `claude` process and matching its `cwd`
against the target session. For that to succeed, your `claude` has to be
inside a tmux pane.

`saturday-claude` is the friction-free way to make that happen — old
sessions and direct `claude` invocations keep working (mayor falls back
to JSONL-direct-write or headless `--resume --print` paths for them),
but Saturday can only inject *instantly* into sessions started this way
(or otherwise inside tmux).

If you're already inside tmux, the script declines and tells you to just
run `claude` directly — no nested tmux sessions.

## Optional shell function

If you want `claude` itself to always wrap into tmux, add this to
`~/.bashrc` or `~/.zshrc`:

```bash
claude() {
    if [ -n "$TMUX" ]; then
        command claude "$@"
    else
        local s="cc-$(basename "$PWD")"
        tmux new-session -A -s "$s" -c "$PWD" "command claude $*"
    fi
}
```

`command claude` bypasses the function to call the real binary inside
tmux. Opt-in only — Saturday doesn't install this for you.

## `saturday-stack`

Bash wrapper that starts (or attaches to) a 3-pane tmux session named
`saturday-stack` running the full Saturday voice loop:

- **Pane 0** — `saturday-watcher` (polls `~/.claude/projects/`, exposes
  per-session state on its Unix socket)
- **Pane 1** — `saturday-mayor --audio-sock /tmp/saturday-audio.sock`
- **Pane 2** — audio sidecar (`saturday-audio/main.py` inside its venv)
  with focus, since SPACEBAR-mute lives there

```bash
saturday-stack          # bring up the whole stack, attach
saturday-stack          # re-running attaches the existing session
```

Idempotent: re-runs attach. `remain-on-exit on` keeps each pane around
after its process exits so you can read crash output. `tmux
respawn-pane` to restart a single pane; `tmux kill-session -t
saturday-stack` to start fresh.

Also runs headless (no pane): `saturday-watcher`, `saturday-stage`
(window choreography).

**Env overrides:**

| var                     | default                              | meaning                                          |
|-------------------------|---------------------------------------|--------------------------------------------------|
| `SATURDAY_DIR`          | `$HOME/Documents/saturday`            | repo root containing `saturday-audio/`           |
| `SOCK`                  | `/tmp/saturday-audio.sock`            | mayor↔audio Unix socket                          |
| `AUDIO_VENV`            | `$SATURDAY_DIR/saturday-audio/.venv`  | venv with faster-whisper, kokoro-onnx, etc.      |

The script sanity-checks before constructing the session: aborts with a
helpful message if `saturday-watcher` / `saturday-mayor` aren't on
`PATH` or in `$(go env GOPATH)/bin`, if `saturday-audio/.venv/bin/activate`
is missing, or if you're already inside tmux.

## `saturday-cockpit`

Bash wrapper that opens one tmux window holding every project you name as
a pane, so `saturday-stage` can zoom or salience-tile the addressed pane
on inject — the alternative to one `saturday-claude` session per project
spread across separate terminals.

```bash
saturday-cockpit ~/Documents/lucida ~/Documents/saturday ~/src/groupchat
saturday-cockpit add <dir> [<dir> ...]   # add pane(s) to a running cockpit
saturday-cockpit stop                    # kill the cockpit window/session
saturday-cockpit stop <slot|name|%pane>  # stop one pane, drop its manifest row
saturday-cockpit status                  # slot, name, state, dir, session, pane
```

`status` shows one of these states per pane:

| State | Meaning |
|---|---|
| `busy` | working on a turn |
| `waiting` | needs an answer from you |
| `idle` | at its prompt; a message watch (`dispatch-wait`) may be running |
| `background-job` | at its prompt, with some other background command still running |
| `shell` | at its prompt with a background command that can't be identified |
| `suspended` | stopped with ctrl+z; `saturday-cockpit wake` continues it |
| `frozen` | its cgroup is paused, for example by a memory protector |
| `dead` | exited |
| `watch` | a `watch` pane, not a claude |
| `-` | no session record |

`busy`, `waiting`, `idle` and `shell` are Claude Code's own words from its
session record, so a later version may show others.

Session name is `cc-cockpit` (matches stage's activity allowlist). Hotkeys
work anywhere in tmux once a cockpit has run once: `Alt+1`..`9` jumps to
pane N zoomed full-screen (press again to un-zoom), `Alt+0` forces the
tiled overview, `Alt+n` (the letter) goes to the next pane with a question,
else the one that finished longest ago unseen.

It also starts without a terminal, from a service, a script or another
Claude Code session. The tmux server then gets a systemd scope of its own, so
it outlives the caller; the window is 240x70 (`COCKPIT_SIZE`) instead of
tmux's 80x24; and a calling session's own variables stay out of the panes.
`--prompt "text"` sends a new pane its first message, and `--dispatch-name
NAME` sets its MCP Dispatch agent name; both take a single dir, at launch or
with `add`. tmux refuses a launch line over about 16 KB, so for a longer
message put it in a file and tell the session to read that.

See the script's own header comment for `add --resume`,
`add --pellicle`, and env overrides (`COCKPIT`, `COCKPIT_TILE`).

## Install

The Go binaries are installed via `make install` from the workspace
root. The bash launchers in this directory ship separately — copy them
to the same `bin` directory once:

```bash
cp bin/saturday-claude bin/saturday-stack bin/saturday-cockpit "$(go env GOPATH)/bin"
chmod +x "$(go env GOPATH)/bin/saturday-claude" \
         "$(go env GOPATH)/bin/saturday-stack" \
         "$(go env GOPATH)/bin/saturday-cockpit"
```
