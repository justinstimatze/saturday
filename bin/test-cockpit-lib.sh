#!/usr/bin/env bash
# test-cockpit-lib.sh — fixture tests for bin/cockpit-lib.sh. Builds a fake
# $HOME with ~/.claude/projects/ entries shaped like Claude Code's own, so
# no real transcripts are read. Run via `make shell-check`, or directly.
# COCKPIT_LIB overrides which lib is sourced (for checking a candidate fix).

set -uo pipefail

lib="${COCKPIT_LIB:-$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/cockpit-lib.sh}"
# shellcheck source=cockpit-lib.sh
source "$lib"
unset COCKPIT_RESUME_PROMPT   # a cockpit pane may export one; the tests want the default

fixture="$(mktemp -d)"
trap 'rm -rf "$fixture"' EXIT
HOME="$fixture/home"
work="$(cd "$fixture" && pwd -P)/work"
mkdir -p "$HOME/.claude/projects" "$work/a.b" "$work/a-b" "$work/x_y" "$work/plain" "$work/never" \
    "$work/café" "$work/🎉"

# Claude Code's own project-dir encoding (a JS regex, so per UTF-16 code
# unit), written independently of the lib's encode_project_dir so a wrong
# lib can't build fixtures that agree with it.
claude_encode() {
    python3 -c 'import sys; print("".join(c if c.isascii() and (c.isalnum() or c == "-")
        else "-" * (2 if ord(c) > 0xFFFF else 1) for c in sys.argv[1]))' "$1"
}

# transcript <dir> <session-id> <recorded-cwd> <age-seconds>
transcript() {
    local proj
    proj="$HOME/.claude/projects/$(claude_encode "$1")"
    mkdir -p "$proj"
    printf '{"type":"user","cwd":"%s","sessionId":"%s"}\n' "$3" "$2" > "$proj/$2.jsonl"
    touch -d "@$(( $(date +%s) - $4 ))" "$proj/$2.jsonl"
}

# a.b and a-b share one encoded project dir; a-b's session is newer.
transcript "$work/a.b" sess-ab-dot "$work/a.b" 300
transcript "$work/a-b" sess-ab-dash "$work/a-b" 100
transcript "$work/x_y" sess-underscore "$work/x_y" 100
transcript "$work/plain" sess-plain-old "$work/plain" 500
transcript "$work/plain" sess-plain-new "$work/plain" 50
transcript "$work/café" sess-accent "$work/café" 100
transcript "$work/🎉" sess-emoji "$work/🎉" 100

fails=0
expect() { # expect <name> <dir> <want-session-id or empty for a miss>
    local got
    got="$(resolve_last_session "$2" | cut -f1)"
    if [ "$got" = "$3" ]; then
        echo "ok   $1"
    else
        echo "FAIL $1: got '${got}', want '${3}'"
        fails=$((fails + 1))
    fi
}

expect "dotted dir resolves"                  "$work/a.b"   sess-ab-dot
expect "collision picks the matching cwd"     "$work/a-b"   sess-ab-dash
expect "underscore dir resolves"              "$work/x_y"   sess-underscore
expect "newest transcript wins"               "$work/plain" sess-plain-new
expect "relative path resolves"               "$(realpath --relative-to="$PWD" "$work/plain")" sess-plain-new
expect "dir with no project is a miss"        "$work/never" ""
expect "missing dir is a miss"                "$work/gone"  ""
expect "accented dir resolves"                "$work/café"  sess-accent
expect "astral-plane dir resolves"            "$work/🎉"    sess-emoji

# a project dir whose transcripts were all started somewhere else is a miss
rm "$HOME/.claude/projects/$(claude_encode "$work/x_y")/sess-underscore.jsonl"
transcript "$work/x_y" sess-elsewhere "$work/x.y" 10
expect "cwd mismatch is a miss"               "$work/x_y"   ""

same() { # same <name> <got> <want>
    if [ "$2" = "$3" ]; then
        echo "ok   $1"
    else
        echo "FAIL $1: got '$2', want '$3'"
        fails=$((fails + 1))
    fi
}

same "newest skips a taken session" "$(resolve_last_session "$work/plain" sess-plain-new | cut -f1)" "sess-plain-old"
same "all taken is a miss" "$(resolve_last_session "$work/plain" sess-plain-new sess-plain-old || echo miss)" "miss"
same "strip_resume drops --resume <id>" \
    "$(strip_resume 'claude --model m --resume 3f2a-9 --remote-control')" "claude --model m --remote-control"
same "strip_resume drops a bare --resume" \
    "$(strip_resume 'claude --resume --dangerously-skip-permissions')" "claude --dangerously-skip-permissions"
same "strip_resume drops --resume-last" "$(strip_resume 'claude --resume-last')" "claude"

same "resume_id finds the id" "$(resume_id 'claude --resume 3f2a-9 --rc')" "3f2a-9"
same "resume_id, bare --resume" "$(resume_id 'claude --resume --rc')" ""

# with_kickoff's output is run by `sh -c "cd <dir> && exec $cmd"`, so check
# what sh hands claude, not the string: the prompt must land as one argument.
last_arg() { sh -c "set -- $1; eval \"printf '%s' \\\"\\\${\$#}\\\"\""; }
argc() { sh -c "set -- $1; printf '%s' \$#"; }
same "with_kickoff: a named resume gets the prompt as its last argument" \
    "$(last_arg "$(with_kickoff 'claude --rc --resume 3f2a-9')")" "$COCKPIT_RESUME_PROMPT_DEFAULT"
same "with_kickoff: the prompt is one argument" \
    "$(argc "$(with_kickoff 'claude --rc --resume 3f2a-9')")" "5"
same "with_kickoff: non-ASCII survives dash under a C locale" \
    "$(last_arg "$(LC_ALL=C COCKPIT_RESUME_PROMPT="café 'x'" with_kickoff 'claude --resume 3f2a-9')")" "café 'x'"
same "with_kickoff: a fresh session gets no prompt" "$(with_kickoff 'claude --rc')" "claude --rc"
same "with_kickoff: the --resume picker gets no prompt" "$(with_kickoff 'claude --resume')" "claude --resume"
same "with_kickoff: an empty COCKPIT_RESUME_PROMPT resumes silently" \
    "$(COCKPIT_RESUME_PROMPT='' with_kickoff 'claude --resume 3f2a-9')" "claude --resume 3f2a-9"
same "with_kickoff: a custom prompt with quotes survives the shell" \
    "$(last_arg "$(COCKPIT_RESUME_PROMPT="it's \"back\" \$HOME" with_kickoff 'claude --resume 3f2a-9')")" "it's \"back\" \$HOME"

same "with_kickoff: --prompt reaches a fresh session after --" \
    "$(FIRST_PROMPT="it's a go" with_kickoff 'claude --rc')" "claude --rc -- 'it'\\''s a go'"
same "with_kickoff: --prompt follows the resume prompt, as one argument" \
    "$(last_arg "$(COCKPIT_RESUME_PROMPT=Back. FIRST_PROMPT=Go. with_kickoff 'claude --resume 3f2a-9')")" "Back. Go."

same "session_env_names: a session's own variables, not a user's settings" \
    "$(printf '%s\n' PATH=/bin CLAUDECODE=1 CLAUDE_CODE_SESSION_ID=a CLAUDE_CODE_HOST_CREDS_FILE=f CLAUDE_CODE_STARTER_SAVES_NOTHING=1 \
        CLAUDE_CONFIG_DIR=/c CLAUDE_CODE_USE_BEDROCK=1 CLAUDE_CODE_OAUTH_TOKEN=t CLAUDE_CMD=c TMPDIR=/tmp/claude-1000/x |
        session_env_names | tr '\n' ' ')" "CLAUDECODE CLAUDE_CODE_SESSION_ID CLAUDE_CODE_HOST_CREDS_FILE CLAUDE_CODE_STARTER_SAVES_NOTHING TMPDIR "
same "session_env_names: an ordinary TMPDIR isn't one" \
    "$(printf '%s\n' CLAUDECODE=1 TMPDIR=/home/u/tmp | session_env_names)" "CLAUDECODE"
same "session_env_names: nothing outside a session" \
    "$(printf '%s\n' MCP_DISPATCH_AGENT_ID=mine CLAUDE_CODE_ENTRYPOINT=cli | session_env_names)" ""

same "with_dispatch_name sets one" "$(with_dispatch_name 'claude --rc' a-1)" "env MCP_DISPATCH_AGENT_ID=a-1 claude --rc"
same "with_dispatch_name replaces one" \
    "$(with_dispatch_name 'env MCP_DISPATCH_AGENT_ID=a-1 claude --rc' b)" "env MCP_DISPATCH_AGENT_ID=b claude --rc"
same "with_dispatch_name keeps env's other variables" \
    "$(with_dispatch_name 'env FOO=1 MCP_DISPATCH_AGENT_ID=a-1 claude' b)" "env MCP_DISPATCH_AGENT_ID=b FOO=1 claude"
same "with_dispatch_name leaves an env that has options alone" \
    "$(with_dispatch_name 'env -u FOO claude' b)" "env MCP_DISPATCH_AGENT_ID=b env -u FOO claude"
same "with_dispatch_name replaces one ahead of such an env" \
    "$(with_dispatch_name 'env MCP_DISPATCH_AGENT_ID=a-1 env -u FOO claude' b)" "env MCP_DISPATCH_AGENT_ID=b env -u FOO claude"
same "with_dispatch_name removes one" "$(with_dispatch_name 'env MCP_DISPATCH_AGENT_ID=a-1 claude --rc' '')" "claude --rc"
same "with_dispatch_name removes only that" \
    "$(with_dispatch_name 'env FOO=1 MCP_DISPATCH_AGENT_ID=a-1 claude' '')" "env FOO=1 claude"
same "dispatch_name, none" "$(dispatch_name 'claude --rc')" ""

same "with_flags appends a new flag" "$(with_flags 'claude --rc' --dangerously-skip-permissions)" "claude --rc --dangerously-skip-permissions"
same "with_flags replaces a flag and its value" "$(with_flags 'claude --model sonnet --rc' --model opus)" "claude --rc --model opus"
same "with_flags replaces the --flag=value form" "$(with_flags 'claude --model=sonnet --rc' --model opus)" "claude --rc --model opus"
same "with_flags doesn't duplicate a bare flag" "$(with_flags 'claude --rc' --rc)" "claude --rc"
same "with_flags quotes a value with a space" \
    "$(argc "$(with_flags 'claude --rc' --append-system-prompt 'be brief')")" "4"
same "with_flags only appends to a command with quotes" \
    "$(with_flags "claude --name 'a b'" --rc)" "claude --name 'a b' --rc"
start="\"cd '/home/u/src/example.org' && exec claude --model m --resume 396903b6\""
same "start_cmd_dir"                "$(start_cmd_dir "$start")" "/home/u/src/example.org"
same "start_cmd_cmd"                "$(start_cmd_cmd "$start")" "claude --model m --resume 396903b6"
same "start_cmd_dir, unknown shape" "$(start_cmd_dir "bash")" ""

mkdir -p "$HOME/.claude/sessions"
printf '{"pid":4242,"sessionId":"ceddea17","cwd":"/w/notes","name":"Notes","status":"busy"}' \
    > "$HOME/.claude/sessions/4242.json"
same "session_field sessionId" "$(session_field 4242 sessionId)" "ceddea17"
same "session_field name"      "$(session_field 4242 name)"      "Notes"
same "session_field, no record" "$(session_field 4243 name || echo miss)" "miss"

SESSION=cc-test XDG_STATE_HOME="$fixture/state"
printf '3\tclaude\t/w/b\t-\tB\tclaude\ts3\n1\tclaude\t/w/a\tAlpha\t-\tclaude --rc\ts1\n' | manifest_write
same "manifest sorted by slot" "$(manifest_rows | cut -f1 | tr '\n' ' ')" "1 3 "
same "manifest row for slot"   "$(manifest_row_for_slot 3 | cut -f3)" "/w/b"
same "name matches a session name"  "$(manifest_slots_matching b)" "3"
same "name matches a title"         "$(manifest_slots_matching ALPHA)" "1"
same "name matches a dir basename"  "$(manifest_slots_matching a)" "1"
same "unknown name matches nothing" "$(manifest_slots_matching zed)" ""
same "manifest_names"               "$(manifest_names)" "Alpha, B"
same "manifest_row_for_dir"         "$(manifest_row_for_dir /w/a | cut -f1)" "1"
same "manifest_row_for_dir, none"   "$(manifest_row_for_dir /w/zz)" ""
printf '1\tclaude\t/w/a\t-\t-\tclaude\ts1\n2\twatch\t/w/a\tlogs\t-\ttail -f x\t-\n' | manifest_write
same "manifest_row_for_dir skips a watch pane in the same dir" "$(manifest_row_for_dir /w/a | cut -f1)" "1"
touch -d '2001-01-01' "$(manifest_path)"
printf '1\tclaude\t/w/a\t-\t-\tclaude\ts1\n2\twatch\t/w/a\tlogs\t-\ttail -f x\t-\n' | manifest_write
same "unchanged manifest isn't rewritten" "$(date -r "$(manifest_path)" +%Y)" "2001"
printf '1\tclaude\t/w/a\t-\t-\tclaude\ts1\n2\tclaude\t/w/j\t-\t-\tclaude\ts2\n3\twatch\t/w/a\t-\t-\ttail\t-\n' | manifest_write
same "taken_sids: only live slots hold a session" "$(taken_sids 1 3 | tr '\n' ' ')" "s1 "
same "taken_sids: no live slots, nothing taken" "$(taken_sids)" ""
same "transcript_exists"            "$(transcript_exists "$work/a.b" sess-ab-dot && echo y)" "y"
same "transcript_exists, gone"      "$(transcript_exists "$work/a.b" nope || echo n)" "n"
# rotate_on_launch, against a copy of the lib beside a fake rotate tool that
# records its argv, so neither the real tool nor a real transcript is used.
rot="$fixture/rot"; mkdir -p "$rot"
cp "$lib" "$rot/cockpit-lib.sh"
printf '#!/bin/sh\nprintf "%%s " "$@" > "%s/argv"\n' "$rot" > "$rot/saturday-transcript-rotate"
chmod +x "$rot/saturday-transcript-rotate"
transcript "$work/plain" sess-big "$work/plain" 0
big="$HOME/.claude/projects/$(claude_encode "$work/plain")/sess-big.jsonl"
head -c $((2 << 20)) /dev/zero >> "$big"
(
    # shellcheck source=cockpit-lib.sh
    source "$rot/cockpit-lib.sh"
    same "rotate_on_launch: under the threshold, nothing" "$(COCKPIT_ROTATE_MB=3 rotate_on_launch "$work/plain" sess-big)" ""
    same "rotate_on_launch: COCKPIT_ROTATE_MB=0, nothing" "$(COCKPIT_ROTATE_MB=0 rotate_on_launch "$work/plain" sess-big)" ""
    same "rotate_on_launch: no transcript, nothing" "$(COCKPIT_ROTATE_MB=1 rotate_on_launch "$work/plain" nope)" ""
    frag="$(COCKPIT_ROTATE_MB=1 rotate_on_launch "$work/plain" sess-big)"
    touch -d "@$(( $(date +%s) - 200 ))" "$big"
    sh -c "${frag}echo launched" > "$rot/out" 2>&1
    same "rotate_on_launch: a quiet transcript is rotated, then the launch runs" \
        "$(cat "$rot/argv")|$(tail -n1 "$rot/out")" "-min-mb 1 $big |launched"
    exit "$fails"
) || fails=$((fails + $?))
fz="$fixture/frozen"; mkdir -p "$fz/proc/77" "$fz/proc/78" "$fz/cg/app/a.scope" "$fz/cg/app/b.scope"
printf '0::/app/a.scope\n' > "$fz/proc/77/cgroup"; printf 'populated 1\nfrozen 1\n' > "$fz/cg/app/a.scope/cgroup.events"
printf '0::/app/b.scope\n' > "$fz/proc/78/cgroup"; printf 'populated 1\nfrozen 0\n' > "$fz/cg/app/b.scope/cgroup.events"
pf() { COCKPIT_PROC_ROOT="$fz/proc" COCKPIT_CGROUP_ROOT="$fz/cg" pane_frozen "$1" && echo yes || echo no; }
same "pane_frozen: frozen scope" "$(pf 77)" "yes"
same "pane_frozen: thawed scope" "$(pf 78)" "no"
same "pane_frozen: no such pid"  "$(pf 79)" "no"
ds="$fixture/ds"; mkdir -p "$ds/proc/501" "$ds/proc/502" "$ds/proc/601" "$ds/proc/602"
printf '501 (python3) S 502 x\n' > "$ds/proc/501/stat"; printf '502 (uv) S 900 x\n' > "$ds/proc/502/stat"
printf '601 (python3) S 602 x\n' > "$ds/proc/601/stat"; printf '602 (tmux: server) S 1 x\n' > "$ds/proc/602/stat"
status_out='live agents: 3
  a-1  (pid 501)  unread:2  NOT LISTENING
  b-2  (pid 601)  unread:1  NOT LISTENING
  c-3  (pid 700)  unread:4'
same "deaf_mail_panes: walks a deaf agent up to its pane" \
    "$(COCKPIT_PROC_ROOT="$ds/proc" deaf_mail_panes 900 333 <<< "$status_out")" "900 2"
same "parent_pid: a comm with a space" "$(COCKPIT_PROC_ROOT="$ds/proc" parent_pid 602)" "1"
# claude 900 has an MCP server in its own session, plus the processes on stdin
bgsh() { { printf '  900   1   900 claude --model x\n  901 900   900 python3 /x/server.py\n'; cat; } | bg_shells 900; }
watch_sh='  910 900   910 bash -c eval /x/bin/dispatch-wait
  911 910   910 python3 /x/bin/dispatch-wait'
same "bg_shells: no background shell" "$(bgsh < /dev/null)" ""
same "bg_shells: only a message watch" "$(bgsh <<< "$watch_sh")" "watch"
same "bg_shells: a watch with options" \
    "$(bgsh <<< $'  910 900   910 bash -c x\n  911 910   910 /usr/bin/python3.12 -u /x/dispatch-wait --follow')" "watch"
same "bg_shells: a watch started without python in front" "$(bgsh <<< '  910 900   910 /x/bin/dispatch-wait')" "watch"
same "bg_shells: a watch and a build" "$(bgsh <<< "$watch_sh"$'\n  920 900   920 bash -c make\n  921 920   920 make')" "job"
same "bg_shells: a command that only mentions the watch" \
    "$(bgsh <<< $'  910 900   910 bash -c grep dispatch-wait log\n  911 910   910 grep dispatch-wait log')" "job"
same "bg_shells: a watch in the same shell as other work" "$(bgsh <<< "$watch_sh"$'\n  912 910   910 sleep 900')" "job"
same "bg_shells: a job orphaned in the watch's shell" \
    "$(bgsh <<< "$watch_sh"$'\n  912   1   910 sleep 900')" "job"
same "bg_shells: a program that started a watch itself" \
    "$(bgsh <<< $'  910 900   910 bash -c x\n  911 910   910 python3 loop.py\n  912 911   910 python3 /x/dispatch-wait')" "job"
same "bg_shells: a watch run through uv and timeout" \
    "$(bgsh <<< $'  910 900   910 /bin/bash -c x\n  911 910   910 timeout 60 uv run /x/dispatch-wait\n  912 911   910 /x/uv run /x/dispatch-wait\n  913 912   910 /x/python3 /x/dispatch-wait')" "watch"
same "bg_shells: a job with <defunct> in its arguments" \
    "$(bgsh <<< "$watch_sh"$'\n  920 900   920 grep -r <defunct> /x')" "job"
same "bg_shells: another claude's shell doesn't count" "$(bgsh <<< '  930 800   930 sleep 900')" ""
same "bg_shells: a finished shell not yet reaped" "$(bgsh <<< '  930 900   930 [bash] <defunct>')" ""
same "dash/undash round trip"  "$(undash "$(dash '')")|$(undash "$(dash 'a	b')")" "|a b"

if [ "$fails" -gt 0 ]; then
    echo "$fails failure(s)"
    exit 1
fi
echo "all passed"
