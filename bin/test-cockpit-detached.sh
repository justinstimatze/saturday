#!/usr/bin/env bash
# test-cockpit-detached.sh — tests for a cockpit started with no terminal
# attached, against a private tmux server (its own TMUX_TMPDIR, so the real
# cc-cockpit is never touched): window size, the environment panes get, the
# systemd scope, --prompt and --dispatch-name. A fake claude records its
# arguments and environment and sleeps. Run via `make shell-check`, or
# directly.

set -uo pipefail

if ! command -v tmux >/dev/null; then
    echo "skip (no tmux)"
    exit 0
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
cockpit="${COCKPIT_BIN:-$here/saturday-cockpit}"
# Stop if either mktemp fails. An empty TMUX_TMPDIR means the default socket,
# and the kill-server below would take down the real cockpit.
fixture="$(mktemp -d)" && fixture="$(cd "$fixture" && pwd -P)" || exit 1
# a unix socket path must fit in 108 bytes, so the socket dir is short
sock="$(mktemp -d /tmp/cockpit-test.XXXXXX)" || exit 1
export HOME="$fixture/home" XDG_STATE_HOME="$fixture/state" TMUX_TMPDIR="$sock"
export COCKPIT=cc-test COCKPIT_RESUME_PROMPT='' COCKPIT_ATTENTION=0
unset TMUX TMUX_PANE CLAUDE_CMD COCKPIT_SIZE MCP_DISPATCH_AGENT_ID
for v in $(env | sed -n 's/^\(CLAUDE[A-Z_]*\)=.*/\1/p'); do unset "$v"; done
work="$fixture/work/alpha"
mkdir -p "$HOME/.claude/projects" "$work" "$fixture/work/beta" "$fixture/bin"
cleanup() {
    tmux kill-server 2>/dev/null
    rm -rf "${fixture:?}"/* "${sock:?}"/*
    rmdir "$fixture" "$sock"
}
trap cleanup EXIT

fake="$fixture/fakeclaude"
cat > "$fake" <<SH
#!/bin/sh
env > '$fixture/env.'\$\$ && mv '$fixture/env.'\$\$ '$fixture/env'
printf '%s|' "\${MCP_DISPATCH_AGENT_ID:--}" "\$@" >> '$fixture/launches'
echo >> '$fixture/launches'
exec sleep 600
SH
chmod +x "$fake"
export CLAUDE_CMD="$fake"

# a systemd-run on PATH that records its use; SCOPE_FAIL=1 makes it act like
# a host with no user manager, SCOPE_OLD=1 like a version before 254
real_systemd_run="$(command -v systemd-run || true)"
cat > "$fixture/bin/systemd-run" <<'SH'
#!/bin/sh
echo "$*" >> "$FIXTURE/scopes"
[ -z "${SCOPE_FAIL:-}" ] || exit 1
case "${SCOPE_OLD:-} $*" in "1 "*--expand-environment*) exit 1 ;; esac
while [ "${1#-}" != "$1" ]; do [ "$1" = -- ] && { shift; break; }; shift; done
exec "$@"
SH
chmod +x "$fixture/bin/systemd-run"
export FIXTURE="$fixture"
real_path="$PATH"
export PATH="$fixture/bin:$PATH"

fails=0
same() { # same <name> <got> <want>
    if [ "$2" = "$3" ]; then
        echo "ok   $1"
    else
        echo "FAIL $1: got '$2', want '$3'"
        fails=$((fails + 1))
    fi
}
reset() {
    tmux kill-server 2>/dev/null
    for _ in $(seq 50); do tmux list-sessions >/dev/null 2>&1 || break; sleep 0.1; done
    rm -rf "${fixture:?}"/state "${fixture:?}"/launches "${fixture:?}"/scopes "${fixture:?}"/env
}
size() { tmux display-message -p -t cc-test:^ '#{window_width}x#{window_height}'; }
panes() { tmux list-panes -s -t cc-test 2>/dev/null | wc -l; }
launches() { # launches <n>: wait for n launches, print the last
    for _ in $(seq 50); do
        [ "$(cat "$fixture/launches" 2>/dev/null | wc -l)" -ge "$1" ] && break
        sleep 0.1
    done
    tail -1 "$fixture/launches"
}
# with_session <cmd>...: run it as if from inside a headless Claude session
with_session() {
    env CLAUDECODE=1 CLAUDE_CODE_ENTRYPOINT=sdk-cli CLAUDE_CODE_SESSION_ID=caller CLAUDE_PID=1 \
        CLAUDE_CODE_MESSAGING_SOCKET=/nowhere AI_AGENT=x MCP_DISPATCH_AGENT_ID=caller-name \
        TMPDIR="$fixture/claude-1000/caller" CLAUDE_CONFIG_DIR="$fixture/config" "$@"
}
mkdir -p "$fixture/claude-1000/caller"
leaks='^(CLAUDECODE|CLAUDE_CODE_(ENTRYPOINT|SESSION_ID|MESSAGING_SOCKET)|CLAUDE_PID|AI_AGENT|MCP_DISPATCH_AGENT_ID)=|^TMPDIR=.*/claude-1000/'

# ---- started with no terminal, from inside a Claude session
with_session "$cockpit" "$work" > "$fixture/start.out" 2>&1; rc=$?
same "a start with no terminal exits 0" "$rc" "0"
same "  at 240x70" "$(size)" "240x70"
launches 1 > /dev/null
same "  its pane gets none of the caller's session variables" "$(grep -cE "$leaks" "$fixture/env")" "0"
same "  but keeps a setting the user exports" \
    "$(grep -c '^CLAUDE_CONFIG_DIR=' "$fixture/env")" "1"
same "  the server is started in a scope" "$(grep -c -- '--scope.* tmux new-session' "$fixture/scopes")" "1"
"$cockpit" add "$fixture/work/beta" > /dev/null 2>&1
same "  add doesn't start another" "$(grep -c -- 'tmux new-session' "$fixture/scopes")" "1"
same "  and leaves the size" "$(size)" "240x70"

reset
COCKPIT_SIZE=300x90 SCOPE_FAIL=1 "$cockpit" "$work" > /dev/null 2>&1; rc=$?
same "without a systemd user manager it still starts" "$rc $(panes)" "0 1"
same "  at COCKPIT_SIZE" "$(size)" "300x90"
reset
SCOPE_OLD=1 "$cockpit" "$work" > /dev/null 2>&1; rc=$?
same "a systemd-run without --expand-environment still gives a scope" \
    "$rc $(grep -c -- '--scope.* tmux new-session' "$fixture/scopes")" "0 1"
COCKPIT_SIZE=wide "$cockpit" status > /dev/null 2>&1; rc=$?
same "a COCKPIT_SIZE that isn't CxR is a usage error" "$rc" "2"

# ---- a server already running small, with a session's environment in it
reset
with_session tmux new-session -d -s cc-test "sleep 600"
same "(a bare detached session is 80x24)" "$(size)" "80x24"
"$cockpit" add "$work" > /dev/null 2>&1
same "add grows a cockpit nobody is attached to" "$(size)" "240x70"
launches 1 > /dev/null
same "  and clears a leaked session environment from its server" "$(grep -cE "$leaks" "$fixture/env")" "0"
same "  without pinning the window size" "$(tmux show-options -wqv -t cc-test:^ window-size)" ""

if command -v script >/dev/null; then
    # term <cols> <rows> <cmd>: run it on a terminal of that size
    term() { TERM=xterm script -qec "stty cols $1 rows $2; $3" /dev/null > /dev/null 2>&1 < <(sleep 60 > /dev/null 2>&1) & }
    attached() {
        for _ in $(seq 50); do
            [ -n "$(tmux list-clients -t cc-test 2>/dev/null)" ] && break
            sleep 0.1
        done
        sleep 0.3
    }
    term 100 30 "tmux attach -t cc-test"; attached
    same "  a terminal attaching later sets its own size" "$(size)" "100x29"
    "$cockpit" add "$fixture/work/beta" > /dev/null 2>&1
    same "add leaves the size to an attached terminal" "$(size)" "100x29"

    reset
    term 100 30 "'$cockpit' '$work'"; attached
    same "a start at a terminal attaches at its size" "$(size)" "100x29"
    same "  and starts no scope" "$(cat "$fixture/scopes" 2>/dev/null)" ""
    same "  and sets no default-size" "$(tmux show-options -qv -t cc-test default-size)" ""
fi

# ---- first message and dispatch name
reset
msg="Read it; it's \"your\" \$HOME brief"
"$cockpit" --remote-control --dispatch-name alpha-1 --prompt "$msg" "$work" > /dev/null 2>&1
same "--prompt and --dispatch-name reach the first pane" \
    "$(launches 1)" "alpha-1|--remote-control|--|$msg|"
same "  the manifest keeps the name and not the message" \
    "$(cut -f6 "$XDG_STATE_HOME/saturday-cockpit/cc-test.tsv" | tail -1)" \
    "env MCP_DISPATCH_AGENT_ID=alpha-1 $fake --remote-control"
"$cockpit" add --dispatch-name alpha-1 "$fixture/work/beta" > /dev/null 2>&1; rc=$?
same "a name a live pane has is refused" "$rc $(panes)" "1 1"
env -u CLAUDE_CMD "$cockpit" add "$work" > /dev/null 2>&1
same "a second pane on the same dir doesn't take its name" "$(launches 2)" "-|--remote-control|"
"$cockpit" add --prompt hello --dispatch-name beta-1 "$fixture/work/beta" > /dev/null 2>&1
same "add takes both too" "$(launches 3)" "beta-1|--|hello|"
"$cockpit" add --prompt hello "$work" "$fixture/work/beta" > /dev/null 2>&1; rc=$?
same "--prompt with two dirs is a usage error" "$rc $(panes)" "2 3"
"$cockpit" add --dispatch-name 'a b' "$work" > /dev/null 2>&1; rc=$?
same "a dispatch name with a space is a usage error" "$rc $(panes)" "2 3"

beta="$(tmux list-panes -s -t cc-test -F '#{pane_id} #{@cockpit_dir}' 2>/dev/null | sed -n "s|^\(%[0-9]*\) .*/beta$|\1|p")"
proj="$HOME/.claude/projects/$(printf '%s' "$fixture/work/beta" | tr -c 'A-Za-z0-9-' '-')"
mkdir -p "$proj"
printf '{"type":"user","cwd":"%s","sessionId":"sess-beta"}\n' "$fixture/work/beta" > "$proj/sess-beta.jsonl"
"$cockpit" restart "$beta" > /dev/null 2>&1
same "restart keeps the name and doesn't repeat the message" "$(launches 4)" "beta-1|--resume|sess-beta|"
kill "$(tmux display-message -p -t "$beta" '#{pane_pid}')"
for _ in $(seq 50); do [ "$(tmux display-message -p -t "$beta" '#{pane_dead}')" = 1 ] && break; sleep 0.1; done
env -u CLAUDE_CMD COCKPIT_RESUME_PROMPT=resumed. "$cockpit" add --resume --prompt "Now go." beta > /dev/null 2>&1
same "--resume --prompt sends one message, resume prompt first" \
    "$(launches 5)" "beta-1|--resume|sess-beta|--|resumed. Now go.|"

# ---- the real thing: a cockpit started by a service outlives the service
export PATH="$real_path"
if [ -n "$real_systemd_run" ] && systemd-run --user --scope --quiet --collect true >/dev/null 2>&1; then
    reset
    systemd-run --user --wait --quiet --collect --setenv=HOME="$HOME" --setenv=PATH="$PATH" \
        --setenv=XDG_STATE_HOME="$XDG_STATE_HOME" --setenv=TMUX_TMPDIR="$sock" --setenv=COCKPIT=cc-test \
        --setenv=COCKPIT_ATTENTION=0 --setenv=CLAUDE_CMD="$fake" \
        -- "$cockpit" "$work" > /dev/null 2>&1
    sleep 0.5
    same "a cockpit started by a systemd service outlives it" "$(panes)" "1"
    reset
    # shellcheck disable=SC2016  # literal on purpose
    msg='keep ${HOME} and $$ as they are'
    "$cockpit" --prompt "$msg" "$work" > /dev/null 2>&1
    same "systemd-run doesn't expand variables in --prompt" "$(launches 1)" "-|--|$msg|"
else
    echo "skip a cockpit started by a systemd service outlives it (no systemd user manager)"
fi

if [ "$fails" -gt 0 ]; then
    echo "$fails failure(s)"
    exit 1
fi
echo "all passed"
