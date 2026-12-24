#!/usr/bin/env bash
# cockpit-lib.sh — tmux-free helpers for bin/saturday-cockpit, split out so
# bin/test-cockpit-lib.sh can exercise them against a fixture $HOME without
# a multiplexer running. Sourced by bin/saturday-cockpit after the backend.

# abs_dir prints $1 as an absolute, symlink-resolved path, or fails if it
# isn't a directory. Every dir the cockpit launches into goes through this:
# a relative `cd 'src/project'` baked into a pane's start command breaks
# the moment that command is re-run from inside the pane's own cwd (a
# respawn), so start commands only ever carry absolute paths.
abs_dir() {
    (cd "$1" 2>/dev/null && pwd -P)
}

# encode_project_dir maps an absolute path to its directory name under
# ~/.claude/projects/. Claude Code replaces every character outside
# [A-Za-z0-9-] with '-', not only '/': ~/src/example.org is
# stored as -home-…-src-example-org, and a dotted parent such as
# ~/.cache becomes --cache. The encoding is lossy (a.b and a-b share a
# name), so resolve_last_session checks each transcript's recorded cwd
# rather than trusting the name alone.
#
# Claude Code does this with a JavaScript regex over the path string, so it
# counts UTF-16 code units: é is one '-', an emoji (outside the BMP) is two.
# An ASCII path takes the fast path; anything else is walked per character
# under a UTF-8 locale. If no UTF-8 locale is installed the walk degrades
# to per-byte, which only misencodes non-ASCII dirs.
encode_project_dir() {
    local LC_ALL=C
    if [[ "$1" != *[^[:print:]]* ]]; then   # C locale: any byte >= 0x80 is non-print
        printf '%s\n' "${1//[^A-Za-z0-9-]/-}"
        return
    fi
    LC_ALL=C.UTF-8
    local out="" ch i cp
    for ((i = 0; i < ${#1}; i++)); do
        ch="${1:i:1}"
        if [[ "$ch" == [A-Za-z0-9-] ]]; then
            out+="$ch"
        else
            printf -v cp '%d' "'$ch"
            if ((cp > 0xFFFF)); then out+="--"; else out+="-"; fi
        fi
    done
    printf '%s\n' "$out"
}

# transcript_cwd prints the first "cwd" a transcript records — the dir its
# session was started in. grep -m1 stops at the first hit, so this stays
# cheap on 100k-line transcripts.
transcript_cwd() {
    local cwd
    cwd="$(grep -m1 -o '"cwd":"[^"]*"' "$1" 2>/dev/null)" || return 1
    cwd="${cwd#\"cwd\":\"}"
    printf '%s\n' "${cwd%\"}"
}

# resolve_last_session <dir> [<taken-id> ...] prints
# "<session-id><TAB><last-written>" for the newest transcript that was
# started in <dir> and isn't one of the taken ids (sessions another pane
# already holds), or fails if there is none.
resolve_last_session() {
    local abs projdir f sid
    abs="$(abs_dir "$1")" || return 1
    shift
    projdir="$HOME/.claude/projects/$(encode_project_dir "$abs")"
    [ -d "$projdir" ] || return 1
    while IFS= read -r f; do
        sid="$(basename "$f" .jsonl)"
        [[ " $* " == *" $sid "* ]] && continue
        [ "$(transcript_cwd "$f")" = "$abs" ] || continue
        printf '%s\t%s\n' "$sid" "$(date -r "$f" '+%F %H:%M')"
        return 0
    done < <(find "$projdir" -maxdepth 1 -name '*.jsonl' -printf '%T@ %p\n' 2>/dev/null |
        sort -rn | cut -d' ' -f2-)
    return 1
}

# strip_resume drops `--resume [<id>]` and `--resume-last` from a command
# string, leaving the launch flags a pane should keep across a resume or
# restart (--model, --remote-control, --dangerously-skip-permissions).
strip_resume() {
    local words=() out=() skip=0 w
    read -ra words <<< "$1"
    for w in "${words[@]}"; do
        if [ "$skip" -eq 1 ]; then
            skip=0
            [[ "$w" == -* ]] || continue
        fi
        case "$w" in
            --resume) skip=1; continue ;;
            --resume-last) continue ;;
        esac
        out+=("$w")
    done
    printf '%s\n' "${out[*]}"
}

# shq <s> prints <s> single-quoted for /bin/sh. bash's printf %q falls back
# to $'...' for non-ASCII text under a C locale, which dash, the /bin/sh that
# tmux runs launch lines with, reads as literal characters.
shq() {
    local q="'\\''"
    printf "'%s'" "${1//\'/$q}"
}

# with_flags <cmd> <flag> [<value>...] ... prints <cmd> with claude flags
# merged in, for `restart <slot> <flags>`. Each flag takes the words after it
# up to the next one starting with "-" as its values. A flag the command
# already carries, bare or as --flag=value, is replaced along with its old
# values, so `--model opus` swaps a model instead of adding a second one. A
# command holding quote characters can't be split into words safely, so the
# flags are only appended to it. Values that aren't plain words are quoted.
with_flags() {
    local cmd="$1" flag key w skip v
    shift
    local -a words out vals
    if [[ "$cmd" == *[\'\"\\]* ]]; then
        for v in "$@"; do cmd="$cmd $(shq_word "$v")"; done
        printf '%s\n' "$cmd"
        return
    fi
    read -r -a words <<< "$cmd"
    while [ "$#" -gt 0 ]; do
        flag="$1"; shift
        vals=()
        while [ "$#" -gt 0 ] && [ "${1#-}" = "$1" ]; do vals+=("$1"); shift; done
        key="${flag%%=*}"
        out=(); skip=0
        for w in "${words[@]}"; do
            if [ "$skip" = 1 ] && [ "${w#-}" = "$w" ]; then continue; fi
            skip=0
            if [ "$w" = "$key" ]; then skip=1; continue; fi
            [ "${w%%=*}" = "$key" ] && [[ "$w" == *=* ]] && continue
            out+=("$w")
        done
        words=("${out[@]}" "$(shq_word "$flag")")
        for v in "${vals[@]}"; do words+=("$(shq_word "$v")"); done
    done
    printf '%s\n' "${words[*]}"
}

# shq_word <s> prints <s> as is when it is a plain word, else shq-quoted.
shq_word() {
    if [[ "$1" =~ ^[A-Za-z0-9_./:=@,+%-]+$ ]]; then printf '%s' "$1"; else shq "$1"; fi
}

# COCKPIT_RESUME_PROMPT is the first message a resumed session receives.
# Without one, a resumed claude sits at an empty prompt: its background tasks,
# Monitor watches and message waits (dispatch-wait) died with the old process,
# and nothing tells it so until a person types. Set it empty to resume silently.
COCKPIT_RESUME_PROMPT_DEFAULT="saturday-cockpit resumed this session in a new process. Background tasks, Monitor watches and message waits (such as dispatch-wait) from before are gone: re-arm the ones you had running, read any messages that arrived meanwhile, then carry on from where you left off."

# with_kickoff <cmd> prints <cmd> with a first message appended as claude's
# positional prompt, shell-quoted for the `exec $cmd` launch line: the resume
# prompt when the command resumes a named session (a fresh session or the
# --resume picker has nothing to pick back up), then $FIRST_PROMPT, which
# `--prompt` sets. Apply it at launch only, never to what tag_pane records, so
# a restart doesn't send it again. The "--" before a --prompt text keeps a
# preceding flag with an optional value (--remote-control [name]) from taking
# the text as that value.
with_kickoff() {
    local prompt="" sep=""
    [ -n "$(resume_id "$1")" ] && prompt="${COCKPIT_RESUME_PROMPT-$COCKPIT_RESUME_PROMPT_DEFAULT}"
    if [ -n "${FIRST_PROMPT:-}" ]; then
        prompt="${prompt:+$prompt }$FIRST_PROMPT"
        sep="-- "
    fi
    if [ -n "$prompt" ]; then
        printf '%s %s%s\n' "$1" "$sep" "$(shq "$prompt")"
    else
        printf '%s\n' "$1"
    fi
}

# session_env_names reads `env` or `tmux show-environment -g` output on stdin
# and prints the names of the variables that identify one running Claude Code
# session: its ids, sockets, entrypoint, host app, and MCP Dispatch name. A
# pane that inherits them is taken for a child of that session, and for
# headless if that one was. Settings a user exports (CLAUDE_CONFIG_DIR,
# CLAUDE_CODE_USE_BEDROCK, CLAUDE_CODE_OAUTH_TOKEN, ...) aren't listed. TMPDIR
# counts only when it is a session's own temp dir. Prints nothing unless
# CLAUDECODE is there too, so an environment that didn't come from a session
# is left alone.
session_env_names() {
    awk -F= '
        $1 == "CLAUDECODE" { inside = 1 }
        $1 ~ /^(CLAUDECODE|AI_AGENT|MCP_DISPATCH_AGENT_ID|CLAUDE_(PID|EFFORT|ENV_FILE|JOB_DIR))$/ ||
        $1 ~ /^CLAUDE_SESSION_[A-Z_]+$/ ||
        $1 ~ /^CLAUDE_CODE_(ENTRYPOINT|EXECPATH|SSE_PORT|REMOTE|PERSONS_COREDUMP_FILTER)$/ ||
        $1 ~ /^CLAUDE_CODE_(SESSION|CHILD|BRIDGE|MESSAGING|HOST|REMOTE|STARTER)_[A-Z_]+$/ ||
        ($1 == "TMPDIR" && $2 ~ /\/claude-[0-9]+(\/|$)/) { names[++n] = $1 }
        END { if (inside) for (i = 1; i <= n; i++) print names[i] }'
}

# dispatch_name <cmd> prints the MCP Dispatch agent name a command sets.
dispatch_name() {
    [[ " $1 " =~ \ MCP_DISPATCH_AGENT_ID=([^ ]*)\  ]] && printf '%s\n' "${BASH_REMATCH[1]}"
    return 0
}

# with_dispatch_name <cmd> <name> prints <cmd> setting that agent name in
# place of any it already set; an empty name just removes it. It lives in the
# command so that the manifest and `restart` keep it.
with_dispatch_name() {
    local cmd="$1" old
    old="$(dispatch_name "$cmd")"
    if [ -n "$old" ]; then
        cmd="${cmd/"env MCP_DISPATCH_AGENT_ID=$old "/env }"
        cmd="${cmd/" MCP_DISPATCH_AGENT_ID=$old "/ }"
        # an env left with nothing to set goes too
        [[ "$cmd" =~ ^env\ +([^-=\ ][^=\ ]*(\ .*)?)$ ]] && cmd="${BASH_REMATCH[1]}"
    fi
    if [ -z "$2" ]; then
        printf '%s\n' "$cmd"
        return
    fi
    # join an existing env, unless it has options: they can't follow a setting
    [[ "$cmd" =~ ^env\ +[^-\ ] ]] && cmd="${cmd#env }"
    printf 'env MCP_DISPATCH_AGENT_ID=%s %s\n' "$2" "$cmd"
}

# resume_id prints the session id after `--resume` in a command string, if
# there is one.
resume_id() {
    local words=() w prev=""
    read -ra words <<< "$1"
    for w in "${words[@]}"; do
        if [ "$prev" = "--resume" ] && [[ "$w" != -* ]]; then
            printf '%s\n' "$w"
            return 0
        fi
        prev="$w"
    done
}

# start_cmd_dir / start_cmd_cmd split a pane start command of the shape this
# script launches, `cd '<dir>' && exec <cmd>`, into its two halves. tmux's
# #{pane_start_command} wraps the whole thing in double quotes; both forms
# are accepted. Anything else prints nothing.
start_cmd_dir() {
    local s="${1#\"}"
    s="${s%\"}"
    [[ "$s" == "cd '"*"' && exec "* ]] || return 0
    s="${s#cd \'}"
    printf '%s\n' "${s%%\' && exec *}"
}
start_cmd_cmd() {
    local s="${1#\"}"
    s="${s%\"}"
    [[ "$s" == *" && exec "* ]] || return 0
    printf '%s\n' "${s#* && exec }"
}

# session_field prints one string field from Claude Code's per-process
# record, ~/.claude/sessions/<pid>.json (sessionId, name, cwd, status).
# Every cockpit pane execs claude, so a pane's pid is that process. The
# record is undocumented and is deleted when the process exits, so every
# caller treats a miss as "unknown", never as an error.
session_field() {
    local f="$HOME/.claude/sessions/$1.json" v
    [ -f "$f" ] || return 1
    v="$(grep -o "\"$2\":\"[^\"]*\"" "$f" 2>/dev/null)" || return 1
    v="${v%%$'\n'*}"
    v="${v#*\":\"}"
    printf '%s\n' "${v%\"}"
}

# pane_frozen succeeds when the cgroup holding pid is frozen. Memory
# protectors such as pressured pause a pane by writing cgroup.freeze on its
# scope; cgroup.events' "frozen 1" says the freeze has actually taken
# effect. Any miss (no such pid, cgroup v1, unreadable file) is "not frozen".
# COCKPIT_PROC_ROOT and COCKPIT_CGROUP_ROOT exist for the tests.
pane_frozen() {
    local proc="${COCKPIT_PROC_ROOT:-/proc}" cg="${COCKPIT_CGROUP_ROOT:-/sys/fs/cgroup}" path
    path="$(sed -n 's/^0:://p' "$proc/$1/cgroup" 2>/dev/null)" || return 1
    [ -n "$path" ] || return 1
    grep -qx 'frozen 1' "$cg$path/cgroup.events" 2>/dev/null
}

# parent_pid prints pid's parent, read after the ")" that closes the comm
# field in /proc/<pid>/stat, since a comm may contain spaces.
parent_pid() {
    local s
    s="$(cat "${COCKPIT_PROC_ROOT:-/proc}/$1/stat" 2>/dev/null)" || return 1
    s="${s##*) }"
    read -r _ s _ <<< "$s"
    printf '%s\n' "$s"
}

# bg_shells <pid> reads `ps -eo pid=,ppid=,sid=,args=` on stdin and says what
# the claude process <pid> has running in the background: "watch" when every
# background shell only waits on MCP Dispatch's dispatch-wait, "job" when any
# runs something else, nothing when none can be seen. Claude Code starts each
# background shell as a child leading a session of its own; its MCP servers
# stay in claude's. A shell is judged by what it is running now, not by its
# command text: every process under it, or orphaned in its session, must be a
# watch, or a shell or plain wrapper with only watches below. Two things don't
# show: a job that left for a session of its own (setsid), and shell builtins
# looping beside a watch.
bg_shells() {
    awk -v root="$1" '
        function base(p) { sub(/.*\//, "", p); return p }
        function is_watch(p,    w, n, i) {
            n = split(args[p], w, " ")
            i = 1
            if (base(w[1]) ~ /^python[0-9.]*$/) for (i = 2; i < n && w[i] ~ /^-/; i++);
            return base(w[i]) == "dispatch-wait"
        }
        function is_wrapper(p,    w) {
            split(args[p], w, " ")
            return base(w[1]) ~ /^-?(ba|da|z|k)?sh$|^(uv|timeout)$/
        }
        function has_job(p,    k, n, i) {
            if (is_watch(p)) return 0
            n = split(kids[p], k, " ")
            if (n == 0 || !is_wrapper(p)) return 1
            for (i = 1; i <= n; i++) if (has_job(k[i])) return 1
            return 0
        }
        $4 ~ /^\[/ && /\] <defunct>$/ { next }
        {
            pid = $1; up[pid] = $2; sid[pid] = $3; kids[$2] = kids[$2] " " pid
            if ($2 == root && $3 == pid) shells[pid] = 1
            sub(/^ *[0-9]+ +[0-9]+ +[0-9]+ +/, ""); args[pid] = $0
        }
        END {
            for (p in sid) {
                # a shell, or a process in its session whose parent has exited
                if (!(sid[p] in shells)) continue
                if (p != sid[p] && (up[p] in sid) && sid[up[p]] == sid[p]) continue
                out = "watch"
                if (has_job(p)) { out = "job"; break }
            }
            if (out) print out
        }'
}

# deaf_mail_panes reads `dispatch-status` (MCP Dispatch's relay snapshot) on
# stdin and prints "<pane pid> <unread>" for each agent that has unread mail
# and no message watch armed: mail nothing will wake it for. An agent's pid
# there is its dispatch server's, a child of the claude process a cockpit
# pane execs, so each is walked up (a few levels at most) until it reaches
# one of the pane pids given as arguments.
deaf_mail_panes() {
    local -A panes=() line
    local p pid n
    for p in "$@"; do panes[$p]=1; done
    while IFS= read -r line; do
        [[ "$line" =~ \(pid\ ([0-9]+)\)\ +unread:([0-9]+)\ +NOT\ LISTENING ]] || continue
        pid="${BASH_REMATCH[1]}"; n="${BASH_REMATCH[2]}"
        [ "$n" -gt 0 ] || continue
        for _ in 1 2 3 4 5 6; do
            if [ -n "${panes[$pid]:-}" ]; then printf '%s %s\n' "$pid" "$n"; break; fi
            pid="$(parent_pid "$pid")" || break
            [ "$pid" -gt 1 ] 2>/dev/null || break
        done
    done
}

# ---- pane manifest ----------------------------------------------------------
#
# One row per slotted pane, so a cockpit can be restored, restarted or
# addressed by name after its panes (and their session records) are gone:
#   slot kind dir title name cmd last_sid
# kind is claude, pellicle or watch; title is an explicit --title; name is
# the session's own name from Claude Code (/rename); cmd is the launch
# command minus any --resume. Tab-separated, "-" for an empty field (bash's
# read collapses consecutive tabs, so an empty field would shift the rest).
# A snapshot of the live panes' own tags (tag_pane in bin/saturday-cockpit),
# retaken on launch, add, watch, restart, status and stop, so a pane closed
# on its own drops out at the next refresh. After a crash or reboot the file
# holds whatever the last refresh saw. kind strip (a pellicle render strip)
# never gets a row.

manifest_path() {
    printf '%s/saturday-cockpit/%s.tsv\n' "${XDG_STATE_HOME:-$HOME/.local/state}" "$SESSION"
}

# manifest_rows prints the data rows (no header), or nothing.
manifest_rows() {
    local p
    p="$(manifest_path)"
    [ -f "$p" ] || return 0
    grep -v '^#' "$p" || true
}

manifest_row_for_slot() {
    manifest_rows | awk -F'\t' -v s="$1" '$1 == s { print; exit }'
}

# manifest_write replaces the manifest with the rows on stdin, sorted by
# slot, via a temp file so a reader never sees half a file. An unchanged
# snapshot leaves the file (and its mtime) alone.
manifest_write() {
    local p tmp
    p="$(manifest_path)"
    mkdir -p "$(dirname "$p")"
    tmp="$p.tmp.$$"
    {
        printf '# slot\tkind\tdir\ttitle\tname\tcmd\tlast_sid  (saturday-cockpit pane manifest)\n'
        sort -t$'\t' -k1,1n
    } >"$tmp" || { rm -f "$tmp"; return 1; }
    if cmp -s "$tmp" "$p"; then rm -f "$tmp"; else mv "$tmp" "$p"; fi
}

# manifest_slots_matching prints the slot of every row whose title, Claude
# session name, or dir basename equals $1, ignoring case — the names status
# shows, so "docs" finds the pane whose session was renamed Docs even
# though its dir is example.org.
manifest_slots_matching() {
    manifest_rows | awk -F'\t' -v w="$1" '
        function base(p) { sub(/.*\//, "", p); return p }
        BEGIN { w = tolower(w) }
        tolower($4) == w || tolower($5) == w || tolower(base($3)) == w { print $1 }'
}

# manifest_row_for_dir prints the claude or pellicle row for an absolute
# dir (the last one, if the same dir holds more than one). A watch pane in
# the same dir never answers: its command and title aren't a claude's.
manifest_row_for_dir() {
    manifest_rows | awk -F'\t' -v d="$1" '$3 == d && ($2 == "claude" || $2 == "pellicle") { row = $0 }
        END { if (row != "") print row }'
}

# transcript_exists <abs-dir> <session-id>: that session's transcript is
# still on disk, so --resume <id> will find it.
transcript_exists() {
    [ -f "$HOME/.claude/projects/$(encode_project_dir "$1")/$2.jsonl" ]
}

# transcript_mtime <abs-dir> <session-id>: when that transcript was last
# written, for a launch note, so a months-old pick is visible.
transcript_mtime() {
    date -r "$HOME/.claude/projects/$(encode_project_dir "$1")/$2.jsonl" '+%Y-%m-%d %H:%M' 2>/dev/null || echo unknown
}

# rotate_transcript <abs-dir> <session-id>: before a resume, archive a
# transcript of COCKPIT_ROTATE_MB or more (default 200; 0 turns it off) whole
# and cut the live copy to what the resume reads, from the last compaction on.
# Claude Code reads the whole file on resume, and a weeks-old session's file
# runs to gigabytes. saturday-transcript-rotate refuses a live session and
# never cuts without a checked archive. Any refusal or failure leaves the
# file as it was and the resume goes ahead on it, so this never blocks one.
rotate_transcript() {
    local f bin
    f="$(transcript_path "$1" "$2")"
    bin="$(rotate_bin_for "$f" "$2")" || return 0
    echo "saturday-cockpit: $2's transcript is over ${COCKPIT_ROTATE_MB:-200} MB; archiving and rotating it before the resume" >&2
    "$bin" -min-mb "${COCKPIT_ROTATE_MB:-200}" "$f" >&2 || true
}

# rotate_on_launch <abs-dir> <session-id> prints a shell fragment for the
# front of a restart's launch line, or nothing when the transcript is under
# the threshold. A restart can't rotate beforehand: the session is still live
# then, and saturday-transcript-rotate also refuses a file written in the last
# two minutes, which a session that just exited always has. So the respawned
# pane waits until the file has been quiet that long, rotates, and only then
# execs claude. The fragment ends in "; " and is plain sh, since tmux runs the
# launch line with /bin/sh.
rotate_on_launch() {
    local f bin mb="${COCKPIT_ROTATE_MB:-200}"
    f="$(transcript_path "$1" "$2")"
    bin="$(rotate_bin_for "$f" "$2")" || return 0
    printf 'echo %s; while [ $(( $(date +%%s) - $(stat -c %%Y %s) )) -lt 130 ]; do sleep 5; done; %s -min-mb %s %s; ' \
        "$(shq "saturday-cockpit: transcript over $mb MB; rotating it once it has been quiet 2 minutes, then resuming")" \
        "$(shq "$f")" "$(shq "$bin")" "$(shq "$mb")" "$(shq "$f")"
}

# transcript_path <abs-dir> <session-id> prints where the transcript lives.
transcript_path() {
    printf '%s\n' "$HOME/.claude/projects/$(encode_project_dir "$1")/$2.jsonl"
}

# rotate_bin_for <transcript> <session-id> prints the rotate tool's path when
# the transcript is at or over COCKPIT_ROTATE_MB, and fails otherwise (under
# the threshold, rotation off, no file, or the tool not built).
rotate_bin_for() {
    local mb="${COCKPIT_ROTATE_MB:-200}" bin
    [ "$mb" = 0 ] && return 1
    [ -f "$1" ] || return 1
    [ "$(stat -c %s "$1" 2>/dev/null || echo 0)" -ge $((mb << 20)) ] || return 1
    bin="$(dirname "${BASH_SOURCE[0]}")/saturday-transcript-rotate"
    [ -x "$bin" ] || bin="$(command -v saturday-transcript-rotate)" || {
        echo "saturday-cockpit: $2's transcript is over ${mb} MB and saturday-transcript-rotate isn't built (make build); resuming it whole" >&2
        return 1
    }
    printf '%s\n' "$bin"
}

# taken_sids <live-slot>... prints the session id of every manifest row
# whose slot is in the list: sessions a live pane holds, which a resume must
# not open a second pane on. A dead or shell pane's row is left out, so the
# session it last held stays free for that slot to resume.
taken_sids() {
    manifest_rows | awk -F'\t' -v live=" $* " '$7 != "-" && index(live, " " $1 " ") { print $7 }'
}

# manifest_names lists every name a row answers to, for error messages.
manifest_names() {
    manifest_rows | awk -F'\t' '
        { n = ($4 != "-") ? $4 : ($5 != "-") ? $5 : $3; sub(/.*\//, "", n); printf "%s%s", sep, n; sep = ", " }
        END { if (sep) print "" }'
}

# dash / undash convert between an empty value and the manifest's "-".
# dash also flattens tabs, the one character a field can't hold.
dash() {
    local v="${1//$'\t'/ }"
    printf '%s\n' "${v:--}"
}
undash() { [ "$1" = "-" ] && return 0; printf '%s\n' "$1"; }
