#!/usr/bin/env bash
# cockpit-backend-tmux.sh — tmux backend for bin/saturday-cockpit.
#
# Most functions here are the same tmux invocation bin/saturday-cockpit made
# directly before the backend split existed, just named and moved. See
# bin/cockpit-backend-ttmux.sh for the other backend, whose header covers why
# the two diverge where they do.
#
# Not used by --boot: the Steel Battalion ritual's edge-splits, growth
# animation, and respawn-based reveal stay inline in bin/saturday-cockpit
# as raw tmux calls. --boot is tmux-only (see the guard at its call site in
# bin/saturday-cockpit), so routing that code through this indirection
# would buy nothing and would risk the one feature that's actually been
# tuned and shipped (v3, 60e63a5).

backend_require() {
    if ! command -v tmux >/dev/null 2>&1; then
        echo "saturday-cockpit: tmux not installed (apt install tmux)." >&2
        exit 1
    fi
}

backend_check_not_nested() {
    if [ -n "${TMUX:-}" ]; then
        echo "saturday-cockpit: already inside tmux. Open a fresh terminal." >&2
        exit 1
    fi
}

backend_has_session() { tmux has-session -t "$SESSION" 2>/dev/null; }
backend_kill_session() { tmux kill-session -t "$SESSION"; }
backend_attach() { exec tmux attach-session -t "$SESSION"; }

# backend_new_session prints the first pane's id.
backend_new_session() {
    local dir="$1" cmd="$2"
    local size=()
    [ "$COCKPIT_HEADLESS" = 1 ] && size=(-x "${COCKPIT_SIZE%x*}" -y "${COCKPIT_SIZE#*x}")
    tmux_start new-session -d -s "$SESSION" -n "cockpit" "${size[@]}" -P -F '#{pane_id}' "cd '$dir' && exec $cmd"
}

# tmux_start runs a tmux command that may start the server. A server stays in
# the systemd unit of whatever started it, so one started by a service (a
# Claude session under `claude remote-control`, a timer) is killed with it.
# With no terminal and no server yet, start it in a scope of its own. From a
# terminal, or without a systemd user manager, it's plain tmux.
#
# Newer systemd-run expands ${VAR} and $$ in its arguments, which would
# rewrite a --prompt or a path; --expand-environment=no stops that. A version
# without the option (before 254) doesn't expand under --scope.
tmux_start() {
    local scope=(systemd-run --user --scope --quiet --collect)
    if [ "$COCKPIT_HEADLESS" = 1 ] && ! tmux list-sessions >/dev/null 2>&1; then
        if "${scope[@]}" --expand-environment=no true >/dev/null 2>&1; then
            scope+=(--expand-environment=no)
        elif ! "${scope[@]}" true >/dev/null 2>&1; then
            scope=()
        fi
    else
        scope=()
    fi
    if [ "${#scope[@]}" -gt 0 ]; then
        # the time too: a pid comes round again while an old scope still runs
        "${scope[@]}" --unit="saturday-cockpit-$$-$(date +%s)" -- tmux "$@"
    else
        tmux "$@"
    fi
}

# backend_ensure_size grows a cockpit nobody is attached to up to
# COCKPIT_SIZE. tmux lays a detached session out at 80x24, too small to split
# far or to read a pane's input box. An attached terminal decides the size
# itself, and does again from the next attach on (hence the window-size unset;
# resize-window sets it to manual).
backend_ensure_size() {
    local w h want_w="${COCKPIT_SIZE%x*}" want_h="${COCKPIT_SIZE#*x}"
    [ -z "$(tmux list-clients -t "=$SESSION" 2>/dev/null)" ] || return 0
    read -r w h <<< "$(tmux display-message -p -t "$SESSION:^" '#{window_width} #{window_height}')"
    [ "$w" -ge "$want_w" ] && [ "$h" -ge "$want_h" ] && return 0
    [ "$w" -gt "$want_w" ] && want_w="$w"
    [ "$h" -gt "$want_h" ] && want_h="$h"
    tmux set-option -t "$SESSION" default-size "${want_w}x$want_h"
    tmux resize-window -t "$SESSION:^" -x "$want_w" -y "$want_h" || return 0
    tmux set-option -wu -t "$SESSION:^" window-size
}

backend_list_pane_ids() {
    local target="${1:-$SESSION}"
    tmux list-panes -s -t "$target" -F '#{pane_id}'
}

# backend_pane_details: one tab-separated row per pane in the session, every
# window (-s), empty values as "-" (see the manifest note in cockpit-lib.sh):
#   pane_id slot pid dead start_command cwd title kind dir cmd sid
# kind/dir/cmd/sid are what the cockpit launched into the pane (tag_pane in
# bin/saturday-cockpit); a pane from an older cockpit has none until
# manifest_refresh adopts it.
backend_pane_details() {
    local f='#{pane_id}	#{?@cockpit_slot,#{@cockpit_slot},-}	#{pane_pid}	#{pane_dead}	#{?pane_start_command,#{pane_start_command},-}	#{?pane_current_path,#{pane_current_path},-}	#{?@cockpit_title,#{@cockpit_title},-}' k
    for k in kind dir cmd sid; do f+="	#{?@cockpit_$k,#{@cockpit_$k},-}"; done
    tmux list-panes -s -t "$SESSION" -F "$f"
}

backend_pane_count() { tmux list-panes -s -t "$SESSION" | wc -l; }

# A session target means the cockpit's first window (^), not whichever
# window is active: a watch pane may have one of its own. -d keeps focus
# where it is: the user may be typing in another pane.
backend_split() {
    local target="$1" dir="$2" cmd="$3"
    [ "$target" = "$SESSION" ] && target="$SESSION:^"
    tmux split-window -d -t "$target" -P -F '#{pane_id}' "cd '$dir' && exec $cmd"
}

# backend_split_strip: a small fixed-height pane ANCHORED ABOVE $target,
# for add_pane_pellicle's render strip. tmux's -b (before) + -c (explicit
# cwd, rather than embedding cd in the command) preserved exactly as the
# pre-backend-split code had it.
backend_split_strip() {
    local target="$1" dir="$2" cmd="$3" lines="$4"
    tmux split-window -d -v -b -l "$lines" -t "$target" -c "$dir" -P -F '#{pane_id}' "$cmd"
}

backend_capture() { tmux capture-pane -t "$1" -p 2>/dev/null; }

# backend_respawn swaps a pane's running command in place: same pane id,
# position and pane options (@cockpit_slot, @cockpit_title), new process.
backend_respawn() { tmux respawn-pane -k -t "$1" "$2"; }
backend_kill_pane() { tmux kill-pane -t "$1"; }
backend_pane_dead() { [ "$(tmux display-message -p -t "$1" '#{pane_dead}' 2>/dev/null)" = "1" ]; }

backend_select_layout() { tmux select-layout -t "$SESSION:^" "$LAYOUT" >/dev/null; }

# A split and a layout change both un-zoom the window. backend_zoomed_pane
# prints the zoomed pane of the cockpit window, or nothing, to hand back to
# backend_rezoom once the new pane is laid out.
backend_zoomed_pane() { tmux display-message -p -t "$SESSION:^" '#{?window_zoomed_flag,#{pane_id},}'; }
backend_rezoom() { [ -z "$1" ] || tmux resize-pane -Z -t "$1"; }

backend_used_slots() {
    tmux list-panes -s -t "$SESSION" -F '#{@cockpit_slot}' 2>/dev/null | grep -E '^[0-9]+$' | sort -n
}
backend_get_slot() { tmux show-options -pqv -t "$1" @cockpit_slot 2>/dev/null || true; }
backend_set_slot() { tmux set-option -p -t "$1" @cockpit_slot "$2"; }
backend_set_title() { tmux set-option -p -t "$1" @cockpit_title "$2"; }
# backend_set_meta / backend_get_meta <pane> <key> [<value>]: the pane's
# @cockpit_<key> option (kind, dir, cmd, sid). Dropped with the pane.
backend_set_meta() { tmux set-option -p -t "$1" "@cockpit_$2" "$3"; }
backend_get_meta() { tmux show-options -pqv -t "$1" "@cockpit_$2" 2>/dev/null || true; }
# ttmux backend needs this (no cwd exposed via its list-panes); tmux's own
# live #{b:pane_current_path} ternary already covers the fallback case, so
# there's nothing for this backend to store.
backend_set_dir() { :; }

# backend_bind_hotkeys — see bin/saturday-cockpit's original bind_hotkeys
# comment block (kept in git history/the plan doc) for the full rationale
# on every design choice below: root-table/global binds so a hardcoded
# session name can't hijack another session's keys, ##{} deferral so
# list-panes' own per-row format isn't collapsed early by run-shell,
# -s + select-window-before-select-pane for the multi-window edge case.
# The jump also sends SIGCONT to the target pane's process: a claude
# suspended with ctrl+z can't take `fg` (its pane has no shell under it,
# by design), so the key already pressed to reach it is what wakes it. A
# no-op on a process that isn't suspended.
_tmux_jump_cmd() {
    printf '%s' "p=\$(tmux list-panes -s -t '#{session_name}' -f '##{==:##{@cockpit_slot},$1}' -F '##{pane_id}' | head -1); [ -n \"\$p\" ] && { kill -CONT \"\$(tmux display-message -p -t \"\$p\" '##{pane_pid}')\" 2>/dev/null; tmux select-window -t \"\$p\" && tmux select-pane -t \"\$p\"; }; tmux resize-pane -Z"
}
backend_bind_hotkeys() {
    tmux set-option -g pane-base-index 1
    for n in 1 2 3 4 5 6 7 8 9; do
        tmux bind-key -n "M-$n" run-shell "$(_tmux_jump_cmd "$n")"
    done
    local pane=10
    for l in "${COCKPIT_HOTKEY_LETTERS[@]}"; do
        tmux bind-key -n "M-$l" run-shell "$(_tmux_jump_cmd "$pane")"
        pane=$((pane + 1))
    done
    tmux bind-key -n M-0 run-shell "tmux if-shell -F '##{window_zoomed_flag}' 'resize-pane -Z' ; tmux select-layout -t '#{session_name}' $LAYOUT"
    tmux set-hook -t "$SESSION" after-kill-pane "select-layout -t $SESSION $LAYOUT"
}

_tmux_pane_hotkey_label() {
    local expr='#{@cockpit_slot}' pane=10 l
    for l in "${COCKPIT_HOTKEY_LETTERS[@]}"; do
        expr="#{?#{==:#{@cockpit_slot},$pane},$l,$expr}"
        pane=$((pane + 1))
    done
    echo "$expr"
}

backend_apply_border_format() {
    tmux set-option -t "$SESSION" remain-on-exit on
    tmux set-window-option -t "$SESSION" pane-border-status top
    tmux set-window-option -t "$SESSION" pane-border-format \
        " $(_tmux_pane_hotkey_label):#{?@cockpit_title,#{@cockpit_title},#{b:pane_current_path}}#{?@cockpit_attn, #{@cockpit_attn},} "
    # The status line runs `attention` every status-interval: it marks
    # panes that need the user (see cockpit_attention) and lists them.
    # Selecting a pane, by key or mouse, counts as looking at it, so its ●
    # goes at once. Alt+n (the letter) runs cockpit_next.
    # COCKPIT_ATTENTION=0 skips all of it.
    if [ "${COCKPIT_ATTENTION:-1}" != 0 ]; then
        local self
        self="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)/saturday-cockpit"
        # COCKPIT_STATUS_EXTRA, if set, is a command whose one-line output
        # goes at the left of the status bar's right side (refreshed with it).
        local extra="" width=60
        if [ -n "${COCKPIT_STATUS_EXTRA:-}" ]; then
            extra="#(${COCKPIT_STATUS_EXTRA}) │ "
            width=140
        fi
        tmux set-option -t "$SESSION" status-right-length "$width"
        tmux set-option -t "$SESSION" status-right "${extra}#($self attention '#{session_name}') %H:%M "
        tmux set-hook -t "$SESSION" after-select-pane \
            "set-option -pF @cockpit_done '#{s/^new /seen /:@cockpit_done}' ; set-option -pF @cockpit_attn '#{s/^●//:@cockpit_attn}'"
        tmux bind-key -n M-n run-shell "'$self' next '#{session_name}'"
    fi
}
