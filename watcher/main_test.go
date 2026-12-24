package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEncodedHomePrefix(t *testing.T) {
	cases := []struct {
		root string
		want string
	}{
		{"/home/alice/.claude/projects", "-home-alice-"},
		{"/home/bob/.claude/projects", "-home-bob-"},
		{"/Users/jane/.claude/projects", "-Users-jane-"},
		{"/home/alice/.claude/projects/", ""}, // trailing slash → no match → empty
		{"/home/alice/projects", ""},          // not a CC projects root
		{"", ""},
	}
	for _, c := range cases {
		got := encodedHomePrefix(c.root)
		if got != c.want {
			t.Errorf("encodedHomePrefix(%q) = %q, want %q", c.root, got, c.want)
		}
	}
}

func TestDecodeProjectName(t *testing.T) {
	cases := []struct {
		encoded    string
		homePrefix string
		want       string
	}{
		{"-home-alice-Documents-saturday", "-home-alice-", "saturday"},
		{"-home-x-code-foo", "-home-x-", "foo"},
		{"-home-x-src-bar-baz", "-home-x-", "bar-baz"},
		{"-home-alice-misc-thing", "-home-alice-", "misc-thing"},                   // no known anchor → return trailing
		{"-home-other-Documents-foo", "-home-alice-", "-home-other-Documents-foo"}, // wrong prefix → returned verbatim
		{"-home-alice-Documents-", "-home-alice-", ""},
		{"-home-alice", "-home-alice-", "~"},                     // session started in $HOME itself
		{"-home-alice-Documents", "-home-alice-", "~/Documents"}, // session started in the workspace parent (not a project)
		{"-home-alice-code", "-home-alice-", "~/code"},
		{"-home-alice-src", "-home-alice-", "~/src"},
	}
	for _, c := range cases {
		got := decodeProjectName(c.encoded, c.homePrefix)
		if got != c.want {
			t.Errorf("decodeProjectName(%q, %q) = %q, want %q", c.encoded, c.homePrefix, got, c.want)
		}
	}
}

func TestLastUserTurnIsTheUsers(t *testing.T) {
	const typed = `{"type":"user","message":{"role":"user","content":"fix the parser"}}`
	cases := []struct {
		name, record, want string
	}{
		{"typed prompt", `{"type":"user","origin":{"kind":"human"},"message":{"content":"now the lexer"}}`, "now the lexer"},
		{"typed prompt with an image", `{"type":"user","message":{"content":[{"type":"image"},{"type":"text","text":"like this"}]}}`, "like this"},
		{"prompt queued mid-turn", `{"type":"attachment","attachment":{"type":"queued_command","commandMode":"prompt","origin":{"kind":"human"},"prompt":"and add a test"}}`, "and add a test"},
		{"compaction summary", `{"type":"user","isCompactSummary":true,"message":{"content":"This session is being continued"}}`, "fix the parser"},
		{"meta record", `{"type":"user","isMeta":true,"message":{"content":"hook output"}}`, "fix the parser"},
		{"plugin prompt", `{"type":"user","origin":{"kind":"plugin"},"message":{"content":"status?"}}`, "fix the parser"},
		{"typed prompt a plugin held and sent on", `{"type":"user","origin":{"kind":"plugin","name":"x","asUser":true},"message":{"content":"yes"}}`, "yes"},
		{"background task notice", `{"type":"user","origin":{"kind":"task-notification"},"message":{"content":"<task-notification>done"}}`, "fix the parser"},
		{"slash command", `{"type":"user","message":{"content":"<command-name>/compact</command-name>"}}`, "fix the parser"},
		{"slash command with arguments", `{"type":"user","message":{"content":"<command-name>/review</command-name>\n<command-message>review</command-message>\n<command-args>the lexer, not the parser</command-args>"}}`, "/review the lexer, not the parser"},
		{"prompt that opens with a tag", `{"type":"user","origin":{"kind":"human"},"message":{"content":"<div> closes too early"}}`, "<div> closes too early"},
		{"shell command run from the prompt", `{"type":"user","message":{"content":"<bash-input>ls</bash-input>"}}`, "fix the parser"},
		{"its output", `{"type":"user","message":{"content":"<bash-stdout>go.mod</bash-stdout><bash-stderr></bash-stderr>"}}`, "fix the parser"},
		{"interrupt marker", `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}`, "fix the parser"},
		{"queued background task notice", `{"type":"attachment","attachment":{"type":"queued_command","commandMode":"task-notification","prompt":"done"}}`, "fix the parser"},
		{"queued peer message", `{"type":"attachment","attachment":{"type":"queued_command","commandMode":"prompt","origin":{"kind":"peer"},"prompt":"hi"}}`, "fix the parser"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var st State
			for _, line := range []string{typed, c.record} {
				var e Event
				if err := json.Unmarshal([]byte(line), &e); err != nil {
					t.Fatal(err)
				}
				applyEvent(&st, e)
			}
			if st.LastUserTurn != c.want {
				t.Errorf("LastUserTurn = %q, want %q", st.LastUserTurn, c.want)
			}
		})
	}

	t.Run("a tool result in a non-human record still counts", func(t *testing.T) {
		var e Event
		line := `{"type":"user","isMeta":true,"message":{"content":[{"type":"tool_result","content":"3 passed"}]}}`
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		var st State
		applyEvent(&st, e)
		if st.LastToolResultTail != "3 passed" {
			t.Errorf("LastToolResultTail = %q", st.LastToolResultTail)
		}
	})
}

func TestHalfWrittenLineIsReadOnceComplete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	add := func(s string) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	w := newWatcher(nil, time.Hour, 30)
	poll := func(initial bool) *SessionEntry {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		w.processFile(path, "p", info, initial)
		return w.sessions[path]
	}

	add(`{"type":"user","message":{"content":"one"}}` + "\n")
	poll(true)
	const line = `{"type":"user","message":{"content":"two"}}` + "\n"
	add(line[:20])
	if got := poll(false); got.EventsSeen != 1 || got.State.LastUserTurn != "one" {
		t.Fatalf("after half a line: %d events, last turn %q", got.EventsSeen, got.State.LastUserTurn)
	}
	add(line[20:])
	if got := poll(false); got.EventsSeen != 2 || got.State.LastUserTurn != "two" {
		t.Errorf("after the rest: %d events, last turn %q; want 2, \"two\"", got.EventsSeen, got.State.LastUserTurn)
	}

	// A whole line and the start of the next in one poll.
	add(line + line[:20])
	poll(false)
	add(line[20:])
	if got := poll(false); got.EventsSeen != 4 {
		t.Errorf("got %d events, want 4", got.EventsSeen)
	}
}
