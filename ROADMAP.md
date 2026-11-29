# Saturday — Roadmap

## Ranked backlog

Reranked 2026-07-14 (second pass) after today's audio safety belt +
socket-timeout fixes landed. Format: rank, item, size, why-now.

**Prior rank 1 (README accuracy pass) shipped as `89792d9`.** Two items
landed that were NOT on the prior backlog — surfaced by real use, not
by planning: the audio SIGUSR1 mute-on-detach path + client watchdog
(safety), and the send-timeout split (noise reduction). Both in
`8f6494a`. Pattern to notice: recent operational hardening has been
reactive to bugs surfaced by using Saturday, not chosen off a plan.

**Rank 1 (`claude/saturday-window-monitoring-rTGp7` branch decision)
resolved 2026-08-22 — ported, not merged.** `saturday-stage` landed on
main as `2e61ac9`, mayor's wiring to it as `385167e`, and an unrelated
socket-permission hardening the branch also carried as `a21a67e`. The
branch predated a lot of what's since shipped (the `--version` flag,
the V0.3.1 `runClientWatchdog` audio safety belt, dynamic CC-version
detection in `directWriteUserTurn`) — a straight merge would have
deleted all of it, so the stage code was hand-spliced onto current
main instead. The origin branch itself is safe to delete now; not done
here.

**Interest re-rank, 2026-08-26 — cuts across tiers, doesn't change any
trigger/blocking status below.** Current pull, ranked by what's actually
wanted next rather than by readiness: voice usage ramping up (tier D,
"Roaming voice" and the wider voice stack generally) → focus-driven
window repositioning (the flat-screen half of this already shipped as
`saturday-stage` tile emphasis, `548d012`; the VR/3D-desktop-substrate
half stays gated on lucida's WebXR mode landing and the Linux XR stack
settling, unaffected by this reorder) → Steel Battalion boot sequence
(tier D, bash-only v1 shipped same day) → register tuning (tier D, effigy
persona from V0.2.7 as the existing base) → dialog clarifier (tier B
rank 7) → callsigns half-2 (tier B rank 5). Everything else in tiers
B/C/D keeps its prior rank; this is a cross-cut of interest, not a
readiness change for anything not named above.

**Interest re-rank, 2026-08-26 (second pass, later same day) — the pull
above resolved fast; tier A is empty again.** Steel Battalion shipped in
full: v1 (`afdea24`) → v3 hero-ring per-role-instrument redesign
(`60e63a5`) → the addressed-respawn flatten fix (`14da778`). Register
tuning's infra half landed too (`6515eaf`/`b26df3f`/`8cc9b27` — vocabulary
awareness + post-generation cope-gate scoring, both wired at the single
`Mayor.speak()` seam); its prose-tweaking half stays genuinely blocked,
not just nominally tier-D — `~/.local/state/saturday/cope-violations.jsonl`
doesn't exist yet, so there's no live-usage evidence to tune from.

Top pull, by explicit user pick over FUI Go TUI spin-out and
multicockpit: the voice stack. **Correction caught while writing this
in** — the specific item picked, Pipecat-style token-level streaming
TTS, already shipped (`dfc98ad`, 2026-08-25 20:36): `RunAskStreaming`
decodes Anthropic's SSE tool-input stream incrementally, and a new
`SpeakStream`/`wordBatcher` in `orchestrator` batches it into
clause-sized chunks for TTS instead of blocking on the full reply. A
second item the same stale memory called still-open (a test seam for
`saturday-voice`'s dial/reconnect/control-message layer) also shipped
first, same day (`6311142`, 17:08) — real fixture-driven coverage of the
stuck-"connecting" regression, dial-failure retry, and reconnect-with-
backoff. Both post-date the project memory this rerank was drafted from;
caught by checking `git log` against the memory's claims rather than
trusting the memory's own "still open" framing, mid-edit.

What's genuinely still open in the voice stack, per the same memory's
last-written status (all three pre-date `6311142`/`dfc98ad`, unconfirmed
whether either shipped commit touches them): barge-in (interrupting
mid-reply), a mid-conversation WebSocket-drop reconnect (`6311142` added
test coverage for the reconnect *path*, not necessarily a live WAN-drop
case), and **multi-session routing + cockpit-tile-resize with 2+ live
sessions** — tonight's test conversations were all single-turn asks
against one session.

**Rerank, third pass — multi-session routing wins the tie, not a coin
flip.** The other two are hardening items (make an existing single-
session path more robust); multi-session routing is the feature the
user named as the actual point of building this over just using Claude's
consumer voice mode: *"I want a fast banter back and forth with the
mayor that's aware of all the other sessions and is watching them
also"* — and `saturday-voice`'s own `orchestrator` already carries the
ask/route/inject/completion core built for exactly this in
`saturday-mayor`'s local-mic path (`llm.RunRoute`,
`llmcore/router.go:56`); `saturday-voice` constructing one
`Orchestrator` per connected client (not shared) means the routing logic
itself is already there and simply hasn't been exercised with 2+
sessions live end-to-end through the WebSocket client, only through
mayor's stdin path. Barge-in and the WAN reconnect stay next in line,
not dropped.

This whole build — `saturday-voice`/`moshiclient`/`orchestrator`
packages, self-hosted Moshi on Modal, Phase 0 through streaming TTS —
isn't tracked in this file's tiers at all; it happened in
`~/.claude/plans/wobbly-honking-valley.md` and project memory, outside
this roadmap's structure. The "Roaming voice" line under
Speculative/later below (a BT-headset plan, correctly marked descoped)
predates all of it and no longer describes the current build. Folding
the real voice-stack status into this file's structure is its own pass,
not done here — flagging the gap so it doesn't get lost.

### A. Bounded, high-leverage, no waiting for a signal

**A1 (`saturday-stack doctor` hook/pidfile check) and A2 (onboarding
consolidation) shipped 2026-08-25** — `202e476` and a rewrite of
`README.md`'s Install section. `doctor` now checks a live session's
`client-detached` hook and audio pidfile directly; the root README's
Install section is a single ordered walkthrough (apt deps, all launcher
binaries, the CC hook wiring, first-run download size, pointers to the
two optional legs) instead of requiring a new user to open six
per-module READMEs to find every step.

**`saturday-stage` tile scaling + resize tweener shipped 2026-08-26** —
`548d012`. `proportionalTile` no longer forces `select-layout
even-horizontal` before every tile-focus (which flattened any real grid or
nested arrangement, e.g. a pellicle status-strip pair, into one row and
destroyed it every time); `resize-pane` already only redistributes space
within a pane's own split-family, so emphasizing the addressed pane within
its real row (`list-panes` geometry sharing top+height) and column (sharing
left+width) siblings just works once that flattening isn't forced. A
`window_zoomed_flag` guard skips the whole operation when a pane is
manually zoomed (its geometry is corrupted for this purpose while zoomed).
Live-verified against the real running `cc-cockpit` 10-pane grid:
hand-computed targets matched measured geometry exactly, an unrelated
footer pane was untouched, and `restore` still reverted cleanly.

The `jonaburg/tmux-animated` adopt-vs-build question is resolved:
hand-rolled a Go port of its actual `animation_step_smoothdamp` formula
(fetched via `curl` and verified against its real `animation.c`, ISC
license, ported not vendored) driving stock `resize-pane` calls, not a
patched tmux binary — sidesteps its "control-mode clients don't animate"
caveat entirely, since that's specific to their patched rendering pipeline
and `saturday-stage` only shells `resize-pane` against a normal
tty-attached session.

Tier A has no open items as of this ship.

### B. Trigger-gated (roadmap explicitly says wait)

| rank | item | trigger not yet met |
|---|---|---|
| 4 | Audio audible cue on force-mute (short tone / TTS after SIGUSR1) | operator missing a force-mute event in practice — not yet seen |
| 5 | Callsigns half-2 (expander resolves referents like *"the bravo one"*) | no callsigns appearing in real session JSONLs yet |
| 6 | Live turn detection (smart-turn) | no reports of premature-send or trailing-speech artifacts |
| 7 | Dialog clarifier (state-of-2) | no observed lossy disambiguation from `--conf-threshold` gating |
| 8 | Per-session lockfile coordination | quiet-window probe hasn't demonstrably missed a collision |

### C. Larger scope

| rank | item | notes |
|---|---|---|
| 9 | Expansion-feedback loop (track user edits post-inject) | Real prompt-tuning payoff. Needs a feedback-storage design. |
| 10 | Ask-mode deep JSONL pull | Only worth building after ask-mode usage shows arcs-alone gap |
| 11 | Drivermap integration | Blocked on drivermap's state export |
| 12 | Effigy-driven verifier (elaboration) | V0.2.7 has a lexical stub; roadmap wants small-LLM version |
| 13 | FUI Go TUI library spin-out | Creative work, not blocking |
| 14 | lucida terminal-mode pane trigger | A CC session triggers lucida to open a transient viz pane via `saturday-cockpit`/`saturday-stage`'s pane machinery, pause, then auto-close. Blocked on lucida's own terminal-only mode existing (see `~/Documents/lucida/idea.md`) and on this roadmap's tile-scaling item landing (the pane open/close primitive this would ride on). |
| 15 | Multicockpit (one cockpit per monitor) | A `saturday-cockpit` per physical monitor, window placement left to the WM — no auto-layout/geometry logic needed. Session-per-monitor is already free: `saturday-cockpit` takes its tmux session name from `$COCKPIT` (`bin/saturday-cockpit:92`), `saturday-stage` already takes `--sock` per instance. The one real gap: `saturday-mayor` is a single daemon with one `StageSock` string (`saturday-mayor/main.go:635`, `:683`) used for every focus/restore call regardless of which cockpit a pane lives in — breaks the moment a second cockpit exists. Fix stays small and mayor stays one brain: `StageSock` becomes a map keyed by pane/session, filled in at add-time by whichever `saturday-cockpit add` created the pane (it already knows its own socket). No registry daemon, no WM-geometry query — most of Saturday doesn't care what cockpit a pane is in, so none of this needs to. No near-term trigger; design is scoped whenever a second monitor pair is worth building for. |
| 16 | ~~Disk-persist `saturday-voice`'s quick-ack pool~~ **Shipped 2026-11-29** (`--ack-cache`). | Small, ready now, no trigger needed — listed here for lack of a better tier. The 5 ack phrases (`ackpool.go`) are pre-synthesized once per process at startup, in-memory only; fine under a long-lived host, but Modal's `scaledown_window=300` (the hosting this session switched to, 2026-09-08) means the TTS container scales to zero after 5 min idle, so every `saturday-voice` restart now re-pays a cold-synthesis tax that used to be a one-time cost under the old Runpod pod. Persist the synthesized PCM to disk once (keyed by phrase text + `--voice`), reload on subsequent startups, re-synthesize only on a cache miss. Doesn't touch live in-session ack latency, already instant from memory. |
| 17 | Migrate `saturday-cockpit` off tmux onto `statico/ttmux` | statico shipped a scripting API (`v0.3.0`/`v0.3.1`, both 2026-09-12) in response to Justin's ask — `API.md`, near-1:1 tmux-CLI compat (`send-keys`, `split-window` returning the new pane id, `capture-pane`, `resize-pane`, `list-panes --json` or `-F '#{pane_id}'`, `rename-pane`, `select-layout`, `set-option`). No fork needed; this is now a straight migration call, not a contribution one. Two real gaps found reading `src/script.rs`/`src/config.rs` live: (1) no per-pane arbitrary tag store — ttmux's pane JSON is only `id`/`window`/`title`/`active`, so `@cockpit_slot`'s free auto-GC-on-pane-death (`bin/saturday-cockpit:172-174`) has no equivalent; would need an external sidecar file keyed by pane id, pruned against `list-panes --json` on each `next_free_slot` call — `@cockpit_title` maps cleanly to `rename-pane` though. (2) no per-keypress shell-out — `keys.<chord>` binds to a fixed scripting-command string parsed at config-load, not a command computed at press time, so the Alt+N jump-to-slot hotkeys (server-global-vs-session-scoped bug fixed in `7f8cefc`) would need to become "rebind `keys.altN` via `set-option` on every topology change" instead of "resolve dynamically on keypress" — workable, but a real mechanism swap, not a port. (3) no `respawn-pane`, `remain-on-exit`, or pane-lifecycle hooks at all — confirmed absent from `src/script.rs` and actively opposed by `src/app.rs`, which reaps a pane the instant its child exits. `--boot` (the Steel Battalion sequence) is built entirely on this trio (`respawn-pane -k`, `#{pane_dead}` polling, a `@boot_main_done` sync latch) and stays tmux-only rather than inventing a replacement sync primitive; also means a `claude` pane that crashes or `/exit`s on its own won't auto-retile under the ttmux backend, only a cockpit-driven close does. **Desires for a future ttmux release, if upstream ever wants them:** a per-pane arbitrary-metadata store (makes gap 1's sidecar file unnecessary), a live/dynamic keybinding-resolution mode (makes gap 2's rebind-on-topology-change workaround unnecessary), and a `respawn-pane`/`remain-on-exit`-equivalent lifecycle primitive (would let `--boot` migrate off tmux too). **Checked 2026-09-29 against v0.6.4:** all three still open, plus two more the cockpit works around (no pane `pid`/`cwd` in `list-panes`, so `status` and `wake` are thinner; no detached `split-window -d`, so `watch` is tmux-only). Filed upstream 2026-09-29: per-pane options (statico/ttmux#5), pane pid/cwd (#6), respawn/remain-on-exit (#7), detached split (#8), press-time key bindings (#9). **Status 2026-09-12: migration shipped** — `COCKPIT_BACKEND` env var (default `tmux`), `bin/cockpit-backend-tmux.sh` (behavior-preserving) and `bin/cockpit-backend-ttmux.sh` (slot-sidecar + rebind-on-change) both landed, `--boot` refuses cleanly under `COCKPIT_BACKEND=ttmux`. Repo still says beta / config format may change before 1.0. |
| 18 | Cockpit attention view ("which pane needs me") — **first slice shipped 2026-11-29**: border marks and a status-line list (`attention`), including unread dispatch mail that no watch will wake a pane for. | One glance at which panes are idle and waiting versus working, without tabbing through them. Reference implementation: `hyperlogue/captain-miao` (per-session rows, highlight what needs attention, read-only). **First slice shipped 2026-09-29:** `saturday-cockpit status` has a STATE column from each pane's Claude Code session record (busy/idle/...), plus suspended and dead. Still open: surfacing it without running a command — a border marker or a stage-driven highlight — and folding in dispatch inbox state, which captain-miao doesn't have. |

### D. Speculative

Federated state · Roaming voice · Breakroom / long-arc · 3D substrate — long horizon, no near-term trigger. See "Speculative / later" below.

**Register tuning — infrastructure half shipped 2026-08-26** —
`6515eaf`, `b26df3f`. Two gaps closed: `EffigyForPrompt()` now appends
a `VOCABULARY[]` block sourced from basanite's live
`~/.config/basanite/known-tics.txt` (input-side awareness, the same
shape as basanite's own `UserPromptSubmit` hook for Claude Code); and
every spoken reply now gets scored post-generation against
`saturday.effigy` by the real `cope-gate --check` engine — wired once
at `Mayor.speak()`, the single point every generator's spoken output
already funnels through, not scattered per-caller. Fire-and-forget,
warn-only, matching cope-gate's own live Stop-hook wiring for this
session exactly (no `-block`): nothing here blocks or rewrites
speech, violations just land in
`~/.local/state/saturday/cope-violations.jsonl` for review. Neither
tool's hook subcommands (`display`/`writecheck`/`hook`) were reusable
directly — all three are bound to a real, validated Claude Code
`session_id` — so this uses each tool's one session-independent
surface (`cope-gate --check`, basanite's plain tic-list file) instead.
**`NEVER[]` rule-budget fix shipped 2026-08-26** — `8cc9b27`. The 2
rules `cope-gate --check` flagged as past its 10-rule budget ("never
read the project name back", "never repeat the user's words back")
turned out to be restatements of the existing "never re-confirm what
was just said" rule, not distinct ones — merged into one rule that
keeps both concrete examples. 12 → 10, no content lost, `cope-gate
--check` no longer warns. Caveat found while verifying: `--check`'s
single-text mode scored the merged rule's own example violations
("you want me to run git status?" in isolation) as clean — this rule
category needs the paired user/assistant turns cope's real Stop hook
sees to judge an echo-back; a bare `--check` can't compare a reply
against what the user actually said. Not a regression from this fix,
just a limit of `--check` mode worth knowing before trusting it to
catch this category of violation.

**Still not done:** the actual prose-level persona tweaking this item
originally meant — no `saturday.effigy` VOICE/TRAITS/NEVER content
beyond the rule-count merge above has changed. Once violations
accumulate in `cope-violations.jsonl` from live usage, the next
tweaking pass should read that log first rather than guessing — the
same lesson the V0.2.7 expander-prompt regression already taught
(appending rules to a tuned prompt dropped its eval pass rate
77%→57%) argues for evidence-driven, structural edits over blind
additions here too.

**Steel Battalion cockpit boot sequence — bash-only v1 shipped
2026-08-26** — `afdea24`. `saturday-cockpit --boot` gives a
freshly launched cockpit a staggered, themed reveal instead of instant
tiling: every pane opens showing `bin/saturday-cockpit-boot-stub`'s
checklist animation (red TESTING rows flipping to blue OK) instead of
its real command, then `tmux respawn-pane -k` swaps in the real command
per pane in order — non-addressed panes first, the addressed pane
(first argv dir) last — each respawn gated on the existing
`wait_pane_settled` race guard (shorter 5s timeout) so real `claude`
respawns keep the same startup-identity protection `add_pane` callers
already rely on. Shipped bash-only, not the stage-driven version the
original design sketched: `saturday-cockpit` never talks to
`saturday-stage`'s socket and stage has no pane-creation hook to attach
to, so the size-choreography half (per-pane resize offsets riding
`saturday-stage`'s smoothdamp tween, `548d012`) stays a disclosed,
deferred phase 2 — touch points identified (`saturday-stage/main.go`'s
`dispatch()`, `WindowSource`, `paneTween`) but not built. Live-verified
against an isolated `COCKPIT=cc-cockpit-boot-test` session, never the
real `cc-cockpit`: correct final geometry and no pane loss, no
content-bleed between panes, and the `remain-on-exit`-set-before-
first-split fix confirmed load-bearing (all panes survive an
instant-exit placeholder with it in place). Still speculative and
unscoped: driving real RGB hardware (a Novation Launchpad X, a chording
keyboard) once the software ritual exists to trigger, and a VR version
in `station`. No trigger for either.

**v3 per-role instrument redesign shipped 2026-08-26** — `60e63a5`.
User verdict on v1 after live use: "pretty light, no real animation" —
and side-by-side panes exposed that N copies of one checklist reads as
repetition Steel Battalion itself never risks (it never shows two
cockpits at once). Rebuilt from a video-vision re-pass of the source
footage (in-game 1st-gen VT startup + a 6fps re-extraction of the
controller cam) plus lucida's FUI reference notes: the boot is now ONE
cockpit of different instruments. `bin/saturday-cockpit-boot-stub` gains
roles — `main` (the center display's frame-verified arc: dark →
progressive 5-bar systems check with the manual's 70% START gate →
VT-OS text boot + scrolling INPUT/OUTPUT log → live-feed frame with
corner readouts and WORK-100% confirm; the respawned claude IS the live
feed), `gauge`/`scope`/`strip`/`radar` peripherals (lit from frame one
per footage — only the center blackout-stages), one reverse-video
confirm flash per instrument, ambient idle motion everywhere, palette
held to red-testing/blue-confirmed. `saturday-cockpit --boot` assigns
roles by peripheral index, slides peripherals in from window edges
(eased sliver grows, stage's 180ms/50ms-tau envelope, no stage socket)
into a hero-ring layout — center pane largest and edge-free, small
instrument ring around it, per the user's own 3x3-with-shrunk-border
direction — held through the reveal, handed back to `COCKPIT_TILE`
after the addressed respawn. `--boot fast` = ~1s snap pacing. Hard
invariant enforced after live tearing was diagnosed: pane content and
pane boundary never animate simultaneously (WINCH doubles as a pause
signal with a 250ms settle debounce; SIGWINCH provably coalesces — 6
resize steps delivered 2 signals — so the debounce is time-based, not
per-signal). Measured: 132 draws landed during active resizes without
the gate, 0 with it. Also fixed en route: the v1 stub was never on
PATH, so every placeholder pane died instantly on `exec: not found`
and remain-on-exit + the respawn loop silently masked it (now falls
back to the script-sibling path); the addressed respawn now waits
(bounded 12s, latched pane option) for the center arc to finish, which
a 3-dir cockpit with fast-settling claudes otherwise cuts mid-
checklist; detached boot sessions size to the launching terminal
instead of 80x24. Live-verified against isolated `COCKPIT=` sessions
only: hero-ring geometry at 3 and 4 peripherals (main largest; edge-
free with a full ring), full arc → real `claude` respawn end-to-end,
`--boot fast`, kill-session leaves zero stub processes within 1s.
START-fail → abort-to-instant-tile stays a sketch in the boot-redesign
design notes, deliberately unbuilt.

## Built (V0 substrate)

- **V0.3.1 — post-release hardening (2026-07-14).** `llmcore` `cache_control` markers on the shared system-prompt seam — every LLM call in the fleet (arc/router/expander/summarizer/classifier/asker/judge) now caches its tools+system prefix server-side; ~10% cost on repeat prefixes, disk cache key unchanged so existing `.cache/*.json` still hit. `bin/saturday-stack` gains `doctor` (pre-launch venv health check) and `repair-audio` (one-word rebuild) with a Python-version drift detector — the audio pane no longer dies silently after an OS Python upgrade. `bin/saturday-claude` gains a `cc-<basename>` collision guard: two projects with the same leaf dir (e.g. `.../dogfood/web` and `.../firecrawl/web`) no longer silently hijack each other's tmux session. `watcher/decodeProjectName` handles `~` and `~/Documents` cases that were leaking raw encoded paths into arc labels. Audio safety belt: `saturday-audio` writes a pidfile and installs a SIGUSR1 handler that force-mutes (no unmute pair — operator must SPACEBAR re-arm); `saturday-stack` sets a tmux `client-detached` hook that hits that pid; mayor runs a redundant client-count watchdog (2 consecutive zeros → SIGUSR1) so open-mic can't persist through a stealth tmux disconnect. Sidecar's socket send timeout split from the recv poll (5s send, 0.1s recv) — kills the spurious `[sock] send failed: timed out — reconnecting` spam that made real socket failures harder to notice.
- **V0.2.7 — Sonnet expander, mic RMS, mayor color register, voice callsigns, effigy.** ExpanderModel upgraded to `claude-sonnet-4-6` (was Haiku); router and a new `SummarizerModel` constant stay on Haiku. Hotphrase opt-in already accepts the latency tax, so trade ms for fewer over-cautious asks. Eval pass-rate dropped 77% → 63% but failure profile shifted from `over_cautious` to `over_eager` — recoverable mistakes beat silent asks. An attempted "expand-v4" Haiku prompt with appended rules regressed 77% → 57%; reverted, lesson recorded in `expander.go` + memory. New audio→mayor frame `{"type":"rms","db":...}` at 5 Hz; mayor mirrors a 32-sample dBFS ring into `MayorState.Rms`; `saturday-thinking` renders a sparkline in the status card (mute = flat, talking = peaks). Mayor stderr now uses a three-act color register: cyan `← utt` (heard), dim cyan `→ route:`, bright yellow `→ Saturday → <project>` (sent), magenta `? expander asks`, red `✗ expander declined`, green `✓ completion report`, bright red `× err`. The `bin/` launcher scripts (`saturday-stack`, `saturday-claude`) are kept symlinked from `$(go env GOPATH)/bin/` to the repo so script edits propagate without a manual reinstall. Eval re-run with v3 prompts captured fresh baseline before model swap. Voice-friendly callsigns now appended to every expand-mode inject as a `[saturday: ...]` rule asking CC to label enumerated items with phonetic callsigns (alpha/bravo/cherry/...) so the user can later say "the bravo one"; verbatim mode skipped (the inject is the literal text). Half-2 of callsigns (expander prompt resolves callsign references in utterances) deferred until callsigns appear in real session JSONL — needs corpus evidence to know what referent patterns to handle. `saturday.effigy` written and wired in (relocated to `llmcore/saturday.effigy`, embedded via `go:embed`, appended to ExpanderSystem and SummarizerSystem with cache prefixes `expand-v3-sonnet-effigy` / `summary-v2`). Eval pass-rate moved 63% → **80%** with the persona file feeding the expander — over_cautious dropped from 5 to 1 because the voice register's "Don't seek validation" rules push toward inject more reliably than the original prompt's bias rules. `llmcore/verifier.go` (V0.2.7 verifier) lexically strips NEVER-list violations from summarizer output (apologies, hedges, preamble, exclamation, performed feeling) — cheap safety net, no extra LLM call. Influences acknowledged in the effigy header: Jarvis pattern (existing), Banks-Mind register, TARS, Bioshock-derived hotphrase.
- `llmcore/` — shared Go package: router/expander prompts + tools, content-hash cache, Anthropic API plumbing, dotenv loader, `State`/`ToolUseSnap` types. Single source of truth across mayor + both evals; cache-key compatible with pre-lift binaries (verified: zero new cache files post-lift).
- `eval/expander_backtest.go` — Haiku-as-expander, Sonnet-as-judge, **0% destructive** on local corpus; pass-rate ~50% (lots of `over_cautious` and `needs_ask_correct`).
- `eval/router/main.go` — Haiku-as-router on `(utterance, N candidates)`, **93% routing accuracy / 4 candidates** on synthetic corpus.
- **V0.1.4 — direct-write inject path for big sessions.** Mayor estimates post-compact tokens (bytes since last `isCompactSummary` ÷ 4); above `--inject-direct-threshold` (default 80k), it skips `claude --resume --print` and appends the user turn directly to the target JSONL under `flock`, with full schema (`parentUuid` chained off latest `last-prompt`'s `leafUuid`, `promptId`, `permissionMode`, etc., empirically captured from CC 2.1.126). Sync hook frames such turns as `(no auto reply — request still pending)` so the live pane reliably acts on next interaction. Eliminates autocompact-divert in big sessions; preserves headless autonomous-background-work in small ones. Probe-verified: a directly-written user turn loaded into context cleanly on `claude --resume`, the model answered based on the dangling turn's content.
- **V0.2.4 — proactive completion reports (Phase 3 of the Jarvis arc).** After a successful tmux or direct-write inject, mayor stamps the target session into `pendingInjects[sessionID]` with the original utterance + the JSONL size at inject time. A polling goroutine ticks every 3 s; when the JSONL has been size-stable for 5 s AND the latest assistant block is `text` (not `tool_use`/`thinking`), mayor pulls `state.last_assistant_text` from the watcher, calls a new `llm.RunSummarize` (Haiku, ≤15-word past-tense report, cache prefix `summary-v1`), and writes `{"type":"speak","text":...}` over the audio sock. User gets *"lucida tests done — 32 passed, 2 failed"* without asking. Filters: 200-byte trivial-growth threshold (one-line bash → no report; the stock ack already played), 5 s minimum-elapsed (instant tasks → silent), 10 min TTL (drop stale tracker entries). The detection heuristic was empirically calibrated by writing `bin/saturday-observe` first — a stdlib-Python probe that tails active CC JSONLs and prints classified per-block events with inter-event timing, validating the assumption that each text/tool_use/thinking block is its own JSONL line and that intra-chain inter-event gaps are <2 s. Audio-sock writes now serialize through a new `audioMu` mutex since the polling goroutine and the synchronous pipeline both write concurrently. `bin/saturday-observe` ships as a debug tool — useful when calibrating future detector tweaks or diagnosing why a completion didn't fire.
- **V0.2.3 — XDG file layout + `saturday-stack` launcher.** Mayor's `.env` and `.cache/` migrated out of repo dirs to XDG-standard paths (`$XDG_CONFIG_HOME/saturday/config`, `$XDG_CACHE_HOME/saturday/llm/`). Legacy `<scriptDir>/.env` fallback preserved for in-repo dev. `bin/saturday-stack` brings up watcher / mayor / audio in a 3-pane tmux session named `saturday-stack`, focuses the audio pane (where SPACEBAR-mute lives), `remain-on-exit on` so dead panes stay readable. Subcommands: `saturday-stack stop|down|kill` cleanly tears down via SIGHUP, `saturday-stack status` lists pane PIDs and current commands. First-run auto-migration: `saturday-mayor/.env` → `~/.config/saturday/config`. Pre-flight checks for venv + binaries before constructing the session.
- **V0.2.2 — Jarvis-pattern voice loop (verbatim default + hotphrase + stock acks).** Wire format gained a `mode` field: `"verbatim"` (default) — utterance text becomes the inject directly, no expander LLM, no narration; `"expand"` — full router+expander pipeline plus narration TTS. Hotphrase prefix `"would you kindly"` (configurable via `--hotphrase`) opts an utterance into expand mode. Sidecar pre-renders 5 stock acknowledgment phrases via Kokoro on startup ("On it.", "Got it.", "Right away.", "Sure thing.", "Doing that now.") and plays a random pick instantly on every utterance — instant audible feedback. Voice blending: `--tts-voice am_adam+af_sarah` averages embeddings. STT speedups: `beam_size=5→1` (free), VAD silence-flush 700→500ms. Vocab handling: terms split on `-`/`_`, alphanumeric-only, period-separated in initial_prompt, capped at 20 (was 60) — kills the over-biasing pattern that caused Whisper to ad-hoc hyphenate unrelated word pairs. `huggingface_hub.try_to_load_from_cache` suppresses repeat unauthenticated-request warnings. Kokoro models pulled from `github.com/thewh1teagle/kokoro-onnx` releases (HF onnx-community variant lacks single voices.bin), cached at `~/.cache/saturday-audio/kokoro/`.
- **V0.2.1 — TTS reply on `action="ask"` (closes the dialog loop).** Mayor's audio socket is now bidirectional: when the expander asks a clarifier, mayor writes `{"type":"speak","text":...}` back over the existing sidecar conn. Sidecar's `conn_manager` (single-owner thread, drains `outbox_q` for utterances out + fills `event_q` from incoming events) hands the speak event to a `tts_player` thread that synthesizes via Kokoro (24 kHz, default voice `af_heart`) and plays through the default output device. `state.tts_playing` event auto-suppresses STT during playback (mic captures TTS audio otherwise → feedback loop); VAD speech-onset shows `…tts` in that window so the indicator distinguishes user-speech-during-tts from normal hearing. Also: V2 expander prompt — explicit "do NOT pre-resolve the answer using state" rule with right-vs-wrong example; cache prefix bumped from `expand-baseline` → `expand-v2` so old cache silently invalidates rather than serving the wrong shape (eval baseline pass-rate now stale until re-run). Mayor cache LRU added: `--cache-max` flag (default 1000 files), startup prune drops oldest by mtime — bounds growth from open-mic's continuous-utterance accumulation.
- **V0.2.0 — audio sidecar (open-mic).** `saturday-audio/main.py` Python sidecar: PortAudio mic capture at 16 kHz mono, Silero VAD utterance segmentation (700 ms silence flush), faster-whisper `small.en` int8 STT on CPU. Emits line-delimited JSON (`{"type":"utterance","text":...,"ts":...}`) over a Unix socket to mayor. Mayor's `--audio-sock <path>` flag swaps the stdin reader for a socket listener; empty (default) keeps stdin mode for testing. Open-mic by default; SPACEBAR in the sidecar's terminal toggles `[live]` / `[muted]` (mute is a hard cutoff before STT — no logging, no emit). `q` quits. Daily transcript log at `~/.claude/saturday/transcripts/YYYY-MM-DD.log`. Wire format extensible: unknown `type` values ignored. `ptt` mode reserved as flag-stub for V0.2.1; smart-turn classifier and TTS reply also deferred.
- **V0.1.5 — tmux send-keys as primary inject path.** When the target session's claude is running inside a tmux pane (discovered by walking `tmux list-panes -aF '#{pane_id} #{pane_pid}'` and descending each pane's `/proc` tree to match cwd), mayor types the expanded prompt + Enter into that pane via `tmux send-keys -l <text>` + `tmux send-keys Enter`. Live claude executes natively — full scrollback, permissions inherit, no autocompact-divert, no orphan dance, no cross-session typing tax. Direct-write and headless paths become fallbacks for non-tmux sessions. Adoption: `bin/saturday-claude` wrapper starts (or attaches to) a per-project tmux session and forwards all CLI args to claude. Naming: tmux session name = `cc-<basename PWD>`, attached via `tmux new-session -A -s` so re-running from the same dir reattaches deterministically. One of the misses is conf=0.95 — a wrong-confident-route — and a V0.1-style abort gate couldn't have caught it in time anyway. Mitigation moves to V0.2 (audio false-positive gating) or to better routing.
- `eval/corpus.example.json` — 30 synthetic samples (shareable, no PII)
- `eval/corpus.json` — local-private corpus drawn from real `~/.claude/projects/` JSONLs (gitignored)
- `watcher/main.go` — Go binary, polls `~/.claude/projects/` at 200ms, exposes per-session state via Unix socket. Stdlib-only.
- `.golangci.yml` — lint config (gosec exclusions for the obvious offenders)

## V0.1 — finish the silent-loop minus voice

- **Injection** — `claude --resume <sid> --print '<text>'` headless. No tmux, no keystroke injection, terminal-emulator-agnostic. Probed live; works clean. See `INJECTION.md` for rationale and probe data.
- **Sync hook** — `UserPromptSubmit` hook that diffs the session JSONL against a per-session cursor and re-injects out-of-band turn context as `<earlier-turn channel="voice">` so the live pane sees Saturday's headless inserts on the user's next interaction. Filters meta turns (`isMeta`, `isCompactSummary`) and slash-command framing (`<command-name>`, `<local-command-stdout>`) to keep voice context clean across `/compact`. Frozen output template for cache stability.
- **Mayor** — `saturday-mayor`, the V0.1 silent-loop orchestrator. Reads stdin → watcher socket query → router (Haiku) → expander (Haiku) → `claude --resume --print` headless. Single mayor process, sequential pipeline. Router and expander prompts mirror `eval/` until shared `llmcore` package lands.
- **No mediator in V0.1.** Originally specced as a ~1s text-mode confirmation gate — cut because the window is too short to be a real abort and there's no false-positive risk in V0.1's stdin-as-STT mode (user authored every input). Mayor execs `claude --resume --print` directly and prints a one-line proposal log to stderr. Real confirmation mechanism (press-to-commit, not press-to-abort) returns in V0.2 if audio surfaces ambiguous transcripts.

## V0.2 — speech in the loop

- `audio/` — Python sidecar: faster-whisper STT (200ms target) + Kokoro TTS for meta-notifications, on a Unix socket. Local STT is for privacy, not performance.
- VAD-driven open-mic with a layered saliency gate (rule pass + small LLM for borderline cases).
- Wire format: `utterance → router → expander → confirmation gate (if needed) → injection`. Each stage testable in isolation; harness covers each. The gate becomes real only if VAD/saliency false-positives demand it.

## V0.3 — Saturday as a Claude Code session itself

- ~~Saturday's effigy persona file~~ — `saturday.effigy` written V0.2.7 (V0.3 prep). VOICE / NEVER / QUIRKS / TRAITS blocks defined; non-applicable game-NPC blocks (ARC, GOALS, RELS, etc.) deliberately omitted. Wiring into expander + summarizer prompts is the next step (file is currently static reference).
- Hook integration via Claude Code's `UserPromptSubmit` + `Stop` hooks.
- `saturday-mayor` Go binary orchestrating watcher + router + expander + injection + audio sidecar via Unix sockets.

## Medium-term

- **Per-session lockfile coordination** — `flock`-based exclusive locks at `~/.claude/saturday/locks/<sid>` taken by both mayor (around `claude --resume --print` exec) and a paired hook in the user's interactive CC (acquire on `UserPromptSubmit`, release on `Stop`). Replaces V0.1.1's quiet-window probe with deterministic mutual exclusion against the user's live writes. Cost: two new hooks, a small state machine, and the assumption that every CC instance the user might type into has the hook installed. Trigger: the quiet-window probe demonstrably misses real collisions, or audio-mode V0.2 produces enough injects per minute that probabilistic mitigation isn't enough.
- ~~**Slow-loop summarizer**~~ — landed as the V0.2.7 arc (`saturday-mayor/main.go::runArcRefresher`, `llmcore/arc.go`, 5-min cadence per active session, Haiku, content-hash cached so unchanged sessions cost nothing). Fed into the expander/router state as `session_arc`. Original spec below preserved for design context.
- **Status indicator (das blinkenlights)** — terminal-corner tag rendered into the *target* CC pane (not just mayor's own terminal) while mayor is processing. Phases: `[heard]` → `[routing]` → `[expanding]` → `[injecting → <project>]` → fading `[done]`. Two reasons it's load-bearing, not cosmetic: (1) in V0.2 audio mode the source utterance isn't visibly typed, so the user has no feedback loop without it. (2) **More fundamental:** when mayor injects via `claude --resume --print`, the target pane's running claude process can't be triggered to refresh — CC is a closed box, only re-reads JSONL on its own turn boundaries. The user sees nothing in the target pane until they next press Enter (which fires the sync hook and surfaces the inject as `<earlier-turn channel="voice">`). Blinkenlights closes that gap by overlaying a status tag *over* the live pane via `/dev/tty` + ANSI absolute-positioning, independent of CC's render loop — the tag lives outside Ink's managed frame, so CC's repaints don't erase it. Mayor resolves the target's claude PID → tty via `/proc/<pid>/fd/0` (or has watcher track it). Trigger: pulled forward — needed even in silent-mode given the target-pane invisibility gap.
- **Live turn detection (cribbed)** — pull LiveKit's open-weights turn-detector or Pipecat's smart-turn into the V0.2 audio sidecar as a single Python call. End-of-utterance from transcript semantics, not just acoustic silence — catches the "uhh let me think" pause that VAD-silence-timeout fumbles. Don't adopt the framework; copy the model. ~2025 saw a wave of OSS in this space (Pipecat, LiveKit Agents, TEN); Saturday's architecture isn't a chat-completion agent loop, so framework adoption is wrong scope — just borrow the smart-turn classifier. Trigger: V0.2 audio false-positives (premature send on hesitation, or trailing speech captured as a second utterance).
- **Dialog management (state-of-2 clarifier)** — when router or expander conf falls below threshold and the audio sidecar exists, Saturday speaks one rising-intonation candidate (`"hindcast?"`); user replies "yes" / "no" / a project name within ~3s; anything else → fall back to silent (drop the utterance). One round, no recursion, fixed answer vocabulary. Keeps disambiguation in the same channel as the original utterance (banter stays live and fluid; only the action — the inject — is async). Constraint: hold the original utterance in mayor's queue for the duration of the clarifier window. Avoids reinventing turn-taking from scratch by deliberately keeping the protocol state-of-2 not open-dialog. Trigger: V0.2 audio working + lossy-disambiguation observed in practice (utterances dropped because `--conf-threshold` gate fired too often).
- **Voice-friendly callsigns (referent grounding)** — when the expander injects into a target session whose response will plausibly enumerate >1 peer items, the inject prefixes a system-prompt rule: "label each item with a phonetically-distinct callsign from a fixed lexicon (NATO alpha/bravo/... or pet-name style: apollo/bear/cloud/dust/ember/...). Reuse callsigns within this session for the same items. Don't label single-item or pure-prose responses." Then voice utterances like `"fix the bear one"` route to the session whose recent `last_assistant_text` contains the `bear` callsign and the expander expands the reference. Labels live in the JSONL — the user reads them on screen, watcher exposes them via `last_assistant_text`, no separate registry. Prior art: NATO ICAO phonetic alphabet (1956, robust under low-fidelity channels and accents), Vimium's link-hint system (keyboard analog), IBM/Nuance "mark-and-recall" patterns. Tradeoffs: lexicon ≤ ~26 covers 99% of real cases; phonetic distinctness > brevity (Whisper handles "alpha" better than "A"); avoid callsigns that collide with the working domain (don't use `git` as a callsign while doing git work). Trigger: V0.2 audio mode + observed referent friction (user trying to say "the third one" or rereading long file paths aloud).
- ~~**Stack startup ergonomics**~~ — landed as `bin/saturday-stack` (V0.2.3): dedicated tmux session with mayor + thinking + audio panes, `stop`/`status`/`doctor`/`repair-audio` subcommands, XDG-standard config/cache paths. Watcher runs headless in the background from V0.2.6 forward. Design discussion below preserved.
- **Drivermap integration** — real-time mechanism profile from [drivermap](https://github.com/justinstimatze/drivermap) fed into expander prompt for state-aware register adaptation (less flag-flipping when the user is in flow_state, more questions when in ambiguity_zone).
- **Effigy-driven verifier** — post-generation check that expansions match persona NEVER list. Runs cheap (small LLM), abstains on ambiguity.
- **Expansion-feedback loop** — track which injected prompts the user edited vs accepted post-inject. Tunes the inject-vs-ask threshold per utterance pattern over time.
- **Ask-mode deep context (recent JSONL pull)** — when Saturday's ask-mode answers questions about another session, arcs cover the broad theme but miss specifics ("what was the exact error in lucida tests", "what file did slimemold just touch"). Defer: pull recent JSONL excerpts from the queried session on the fly — last N blocks, or content-filtered (tool_result containing a keyword from the question), summarize down, fold into the ask-response prompt. Cost is non-trivial: 10s of MB read per ask, extraction latency, a second LLM summarize step to fit response context. Trigger: ask-mode (V0.3) lands, observed gap where arcs alone consistently miss the user's actual question. Until then ask-mode answers from arcs + recent state only; specifics get a "Saturday only knows the arc — go look".
- **Federated state** — Tailscale-synced watcher socket across desktop / laptop / phone. Saturday's state follows the user.
- **Roaming voice** — Aria Me BT headset, mSBC capture, wake-word-or-saliency open-mic. Was descoped in V0.2 because of the BT codec ceiling and warmup latency.

## Speculative / later

- Breakroom modes — Saturday detects fatigue via [drivermap](https://github.com/justinstimatze/drivermap), suggests a quick chess/backgammon round in a side pane.
- Long-arc tracking — drivermap evolving across weeks/months, surfacing patterns that go unnoticed in the moment.
- Register tuning — "vast capability worn casually." Probably the hardest part. Effigy persona + careful expander prompt + post-generation verifier all working together.
- Substrate-presence — Saturday running on every device, with a coherent shared model. Likely needs a pseudo-CRDT for the drivermap profile to merge across devices.

- **3D-desktop substrate (deferred).** Saturday is the mouth/hands; [lucida](https://github.com/justinstimatze/lucida) is the peripheral state-flow indicator (das blinkenlights, intentionally ephemeral); a 3D-desktop substrate (Immersed-like — pattern, not the company) carries the actual terminal/editor windows. Lucida's `mixed3d` mode is already structured for WebXR — the cell-to-canvas rasterizer + `WebXRManager` toggle are the only structural changes. The saturday-side wire is small: mayor emits `{session_id, phase}` on inject; lucida flips the matching tower's tint via the existing danger-mode path. Tower-as-room maps cleanly to saturday's many-sessions model; eye-track + voice obviates the V0.2 callsign workaround — gaze is the referent. The interesting saturday-original move once the substrate exists: **focus-driven window repositioning** — saturday already knows which session is being addressed, so it can move that terminal forward in 3D space and shift others to peripheral, with the 3D-desktop substrate's transform API. Triggers: (a) lucida's WebXR mode lands and proves the spatial extension reads, (b) the OSS Linux XR stack settles enough to pick a 3D-desktop substrate (WayVR / xrdesktop / Stardust XR / per-app WebXR), (c) saturday's session-targeting confidence is high enough that mis-routes don't yank the wrong window forward. Until all three: voice-first, flat-screen-first; VR remains a research direction, not a default mode.
