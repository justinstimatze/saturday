#!/usr/bin/env bash
# test-cockpit-tmux.sh — end-to-end tests for saturday-cockpit's stop,
# status and add --resume against a private tmux server (its own
# TMUX_TMPDIR, so the real cc-cockpit is never touched). A fake claude
# records its arguments and sleeps. Run via `make shell-check`, or directly.

set -uo pipefail

if ! command -v tmux >/dev/null; then
    echo "skip (no tmux)"
    exit 0
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
cockpit="$here/saturday-cockpit"
# Stop if either mktemp fails. An empty TMUX_TMPDIR means the default socket,
# and the kill-server below would take down the real cockpit.
fixture="$(mktemp -d)" && fixture="$(cd "$fixture" && pwd -P)" || exit 1
# a unix socket path must fit in 108 bytes, so the socket dir is short
sock="$(mktemp -d /tmp/cockpit-test.XXXXXX)" || exit 1
export HOME="$fixture/home" XDG_STATE_HOME="$fixture/state" TMUX_TMPDIR="$sock"
export COCKPIT=cc-test COCKPIT_RESUME_PROMPT=''
unset TMUX TMUX_PANE
mkdir -p "$TMUX_TMPDIR" "$HOME/.claude/projects"
trap 'tmux kill-server 2>/dev/null; rm -rf "$fixture" "$sock"' EXIT

fake="$fixture/fakeclaude"
printf '#!/bin/sh\nprintf "%%s\\n" "$*" >> %q\nexec sleep 600\n' "$fixture/launches" > "$fake"
chmod +x "$fake"

jup="$fixture/work/alpha"
mkdir -p "$jup"
proj="$HOME/.claude/projects/$(printf '%s' "$jup" | tr -c 'A-Za-z0-9-' '-')"
mkdir -p "$proj"
for s in sess-own:50 sess-old:5000; do
    printf '{"type":"user","cwd":"%s","sessionId":"%s"}\n' "$jup" "${s%%:*}" > "$proj/${s%%:*}.jsonl"
    touch -d "@$(( $(date +%s) - ${s#*:} ))" "$proj/${s%%:*}.jsonl"
done
# a newer transcript in the same dir that slot 2 never held
printf '{"type":"user","cwd":"%s","sessionId":"sess-newer"}\n' "$jup" > "$proj/sess-newer.jsonl"

manifest="$XDG_STATE_HOME/saturday-cockpit/cc-test.tsv"

# build: slot 1 a watch pane, slot 2 Alpha's claude pane, exited (dead)
build() {
    tmux kill-server 2>/dev/null
    tmux new-session -d -s cc-test -x 200 -y 50 -c "$fixture" "sleep 600"
    tmux set-option -t cc-test remain-on-exit on
    p1="$(tmux list-panes -t cc-test -F '#{pane_id}')"
    p2="$(tmux split-window -t cc-test -P -F '#{pane_id}' "true")"
    tmux set-option -p -t "$p1" @cockpit_slot 1
    tmux set-option -p -t "$p1" @cockpit_kind watch
    tmux set-option -p -t "$p1" @cockpit_dir "$fixture"
    tmux set-option -p -t "$p1" @cockpit_cmd "sleep 600"
    tmux set-option -p -t "$p2" @cockpit_slot 2
    tmux set-option -p -t "$p2" @cockpit_title Alpha
    tmux set-option -p -t "$p2" @cockpit_kind claude
    tmux set-option -p -t "$p2" @cockpit_dir "$jup"
    tmux set-option -p -t "$p2" @cockpit_cmd "$fake"
    for _ in 1 2 3 4 5 6 7 8 9 10; do
        [ "$(tmux display-message -p -t "$p2" '#{pane_dead}')" = 1 ] && break
        sleep 0.1
    done
    mkdir -p "$(dirname "$manifest")"
    printf '1\twatch\t%s\t-\t-\tsleep 600\t-\n2\tclaude\t%s\tAlpha\t-\t%s\tsess-own\n' \
        "$fixture" "$jup" "$fake" > "$manifest"
    : > "$fixture/launches"
}

fails=0
same() { # same <name> <got> <want>
    if [ "$2" = "$3" ]; then
        echo "ok   $1"
    else
        echo "FAIL $1: got '$2', want '$3'"
        fails=$((fails + 1))
    fi
}
panes() { tmux list-panes -s -t cc-test 2>/dev/null | wc -l; }

build
same "attention lists the dead slot" "$("$cockpit" attention cc-test 2>&1)" "x2"
same "  and marks its border option" "$(tmux show -p -t "$p2" -v @cockpit_attn)" "x"
same "  and leaves the watch pane unmarked" "$(tmux show -p -t "$p1" -v @cockpit_attn)" ""
"$cockpit" status > /dev/null 2>&1
same "status keeps a dead pane's last session id" "$(awk -F'\t' '$1 == 2 { print $7 }' "$manifest")" "sess-own"

build
"$cockpit" stop 1 2 > /dev/null 2>&1; rc=$?
same "stop with two targets is a usage error" "$rc" "2"
same "  and leaves the cockpit up" "$(tmux has-session -t cc-test 2>/dev/null && echo up)" "up"
"$cockpit" stop 2 > /dev/null 2>&1; rc=$?
same "stop <slot> exits 0" "$rc" "0"
same "  and kills only that pane" "$(panes)" "1"
same "  and drops its manifest row" "$(awk -F'\t' '$1 == 2' "$manifest")" ""

build
CLAUDE_CMD="$fake" "$cockpit" add --resume Alpha > "$fixture/add.out" 2>&1; rc=$?
same "add --resume on a dead slot exits 0" "$rc" "0"
same "  respawns in place instead of adding a pane" "$(panes)" "2"
for _ in 1 2 3 4 5 6 7 8 9 10; do [ -s "$fixture/launches" ] && break; sleep 0.1; done
same "  resuming the slot's own session" "$(cat "$fixture/launches")" "--resume sess-own"
same "  in slot 2's pane" "$(tmux display-message -p -t "$p2" '#{pane_dead}')" "0"

mkdir -p "$HOME/.claude/sessions"
record() { # record <pane> <session> <status>: what Claude Code would write
    printf '{"sessionId":"%s","cwd":"%s","status":"%s"}' "$2" "$jup" "$3" \
        > "$HOME/.claude/sessions/$(tmux display-message -p -t "$1" '#{pane_pid}').json"
}
record "$p2" sess-own idle
CLAUDE_CMD="$fake" "$cockpit" add --resume Alpha > "$fixture/add-live.out" 2>&1; rc=$?
same "add --resume <name> on a running pane is refused" "$rc" "1"
same "  opens no second pane" "$(panes)" "2"
same "  and names the slot" "$(grep -c 'already running in slot 2' "$fixture/add-live.out")" "1"
rm -f "$HOME/.claude/sessions/"*.json

tmux select-pane -t "$p1"; tmux resize-pane -Z -t "$p1"
CLAUDE_CMD="$fake --resume sess-newer" "$cockpit" add "$jup" > "$fixture/add2.out" 2>&1
same "add leaves focus and zoom on the pane in use" \
    "$(tmux display-message -p -t cc-test: '#{pane_id} #{window_zoomed_flag}')" "$p1 1"
tmux resize-pane -Z -t "$p1"
CLAUDE_CMD="$fake" "$cockpit" add "$jup" > /dev/null 2>&1
same "  and doesn't zoom one that wasn't" \
    "$(tmux display-message -p -t cc-test: '#{pane_id} #{window_zoomed_flag}')" "$p1 0"
same "add points the status line at attention" \
    "$(tmux show -t cc-test -v status-right | grep -c "saturday-cockpit attention '#{session_name}'")" "1"
same "add with --resume <id> in CLAUDE_CMD names that session" \
    "$(grep -c 'resume sess-newer (named in CLAUDE_CMD, last written' "$fixture/add2.out")" "1"
big="$proj/sess-big.jsonl"; printf '{"type":"user","cwd":"%s","sessionId":"sess-big"}\n' "$jup" > "$big"
truncate -s 2M "$big"
CLAUDE_CMD="$fake --resume sess-big" COCKPIT_ROTATE_MB=1 "$cockpit" add "$jup" > "$fixture/add3.out" 2>&1
same "  and trims that session's transcript when it's over the threshold" \
    "$(grep -c "sess-big's transcript is over 1 MB" "$fixture/add3.out")" "1"

# a fake gantline reports whatever activity the test sets for pane 3
mkdir -p "$fixture/bin"
cat > "$fixture/bin/gantline" <<'EOF'
#!/bin/sh
printf '{\n  "activity": "%s",\n  "since": "%s"\n}\n' $(cat "$FAKE_STATE/$3" 2>/dev/null || echo working t0)
EOF
chmod +x "$fixture/bin/gantline"
export FAKE_STATE="$fixture/gantline" PATH="$fixture/bin:$PATH"
mkdir -p "$FAKE_STATE"
marks() { "$cockpit" attention cc-test 2>&1; }
build
p3="$(tmux split-window -d -t cc-test -P -F '#{pane_id}' "sleep 600")"
p4="$(tmux split-window -d -t "$p1" -P -F '#{pane_id}' "sleep 600")"
tmux set-option -p -t "$p3" @cockpit_slot 3; tmux set-option -p -t "$p4" @cockpit_slot 4
CLAUDE_CMD="$fake" "$cockpit" add --resume Alpha > /dev/null 2>&1 # installs the hook and key
same "add binds Alt+n" "$(tmux list-keys -T root | grep -c 'M-n .*saturday-cockpit. next')" "1"
tmux kill-pane -t "$p2"; tmux select-pane -t "$p1"
echo "awaiting_permission t1" > "$FAKE_STATE/$p3"
same "a pane waiting on an answer is marked with no dialog on screen" "$(marks)" "?3"
echo "stopped t2" > "$FAKE_STATE/$p3"
same "a finished turn is marked" "$(marks)" "●3"
echo "idle t3" > "$FAKE_STATE/$p3"
same "  and stays marked once idle" "$(marks)" "●3"
echo "awaiting_permission t4" > "$FAKE_STATE/$p4"; marks > /dev/null
"$cockpit" next cc-test
active() { tmux display-message -p -t cc-test: '#{@cockpit_slot} #{window_zoomed_flag}'; }
same "next goes to the question first, zoomed" "$(active)" "4 1"
"$cockpit" next cc-test
same "  then to the finished pane" "$(active)" "3 1"
tmux select-pane -t "$p1"
same "  which stays seen after leaving it" "$(marks)" "?4"
echo "stopped t5" > "$FAKE_STATE/$p3"
same "a later turn marks it again" "$(marks)" "●3 ?4"
tmux select-pane -t "$p3"; tmux select-pane -t "$p1"
same "a glance between refreshes clears it" "$(marks)" "?4"
echo "elicitation t6" > "$FAKE_STATE/$p4"
same "an MCP server's question is marked" "$(marks)" "?4"
echo "stopped t7" > "$FAKE_STATE/$p3"; marks > /dev/null
echo "working t7" > "$FAKE_STATE/$p4"; marks > /dev/null
tmux break-pane -d -s "$p3"
"$cockpit" next cc-test
same "next reaches a pane in another window (alone there, so no zoom)" "$(active)" "3 0"
echo "stopped t8" > "$FAKE_STATE/$p3"
sleep 60 | tmux -C attach -t cc-test > /dev/null 2>&1 &
for _ in 1 2 3 4 5 6 7 8 9 10; do [ "$(tmux display -p -t "$p3" '#{session_attached}')" = 1 ] && break; sleep 0.1; done
same "a turn that ends while you watch the pane is never marked" "$(marks)" ""
tmux detach-client -s cc-test
echo "stopped t9" > "$FAKE_STATE/$p3"; marks > /dev/null
echo "working t10" > "$FAKE_STATE/$p3"
same "working clears it" "$(marks)" ""

# STATE for a claude at its prompt with background shells. bgclaude <command>...
# runs each in a session of its own, as Claude Code does, then plays claude.
mkdir -p "$fixture/disp"
printf 'import time\ntime.sleep(600)\n' > "$fixture/disp/dispatch-wait"
cat > "$fixture/bgclaude" <<'EOF'
#!/usr/bin/env python3
import subprocess, sys, time
for c in sys.argv[1:]:
    subprocess.Popen(["bash", "-c", c + "; :"], start_new_session=True)
time.sleep(600)
EOF
chmod +x "$fixture/bgclaude"
state() { # state <record status> <background command>...
    local rec="$1" pid n cmd
    shift
    cmd="exec '$fixture/bgclaude'"
    [ "$#" -gt 0 ] && cmd+="$(printf ' %q' "$@")"
    tmux respawn-pane -k -t "${p2:?}" "$cmd"
    pid="$(tmux display-message -p -t "$p2" '#{pane_pid}')"
    for _ in $(seq 1 50); do # until every shell has started its command
        n="$(ps -eo pid=,ppid=,sid= | awk -v r="$pid" '
            { up[$1] = $2 } $2 == r && $3 == $1 { sh[$1] } END { for (p in up) if (up[p] in sh) n++; print n + 0 }')"
        [ "$n" -ge "$#" ] && break
        sleep 0.1
    done
    record "$p2" sess-own "$rec"
    "$cockpit" status 2>/dev/null | awk '$1 == 2 { print $3 }'
    ps -eo pid=,ppid=,sid= | awk -v r="${pid:?}" '$2 == r && $3 == $1 { print "-" $1 }' | xargs -r kill --
}
build
wait_cmd="python3 '$fixture/disp/dispatch-wait'"
same "status: at its prompt with only a message watch is idle" "$(state shell "$wait_cmd")" "idle"
same "status: with other work it is background-job" "$(state shell "$wait_cmd" "sleep 600")" "background-job"
same "status: no shell to be seen, the record's word stands" "$(state shell)" "shell"
same "status: a busy pane with a watch stays busy" "$(state busy "$wait_cmd")" "busy"
printf '#!/bin/sh\nexit 1\n' > "$fixture/bin/ps"; chmod +x "$fixture/bin/ps"
record "$p2" sess-own shell
same "status: ps failing, the record's word stands" "$("$cockpit" status 2>/dev/null | awk '$1 == 2 { print $3 }')" "shell"
rm -f "$fixture/bin/ps"

if [ "$fails" -gt 0 ]; then
    cat "$fixture/add.out" 2>/dev/null
    echo "$fails failure(s)"
    exit 1
fi
echo "all passed"
