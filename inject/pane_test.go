package inject

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestChoosePane(t *testing.T) {
	shared := []claudePane{
		{id: "%1", sessionID: "aaa", cwd: "/work"},
		{id: "%2", sessionID: "bbb", cwd: "/work"},
	}
	cases := []struct {
		name           string
		panes          []claudePane
		sessionID, cwd string
		want           string
	}{
		{"two sessions in one cwd: the id decides", shared, "bbb", "/work", "%2"},
		{"the transcript's cwd moved away from the process's", shared, "aaa", "/work/sub", "%1"},
		{"session not in any pane: no other session's pane", shared, "ccc", "/work", ""},
		{"no record: a single cwd match is used", []claudePane{{id: "%1", cwd: "/work"}}, "aaa", "/work", "%1"},
		{"no record: two cwd matches are ambiguous", []claudePane{{id: "%1", cwd: "/work"}, {id: "%2", cwd: "/work"}}, "aaa", "/work", ""},
		{"an id match beats an earlier cwd match", []claudePane{{id: "%1", cwd: "/work"}, {id: "%2", sessionID: "aaa", cwd: "/work"}}, "aaa", "/work", "%2"},
		{"no record and no cwd", []claudePane{{id: "%1"}}, "aaa", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := choosePane(c.panes, c.sessionID, c.cwd); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// Two panes in one directory on a private tmux server, each a sleep named
// "claude" with a session record like Claude Code's.
func TestFindTmuxPaneSharedCwd(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	// Not t.TempDir(): its path can overrun the unix socket length limit.
	sockDir, err := os.MkdirTemp("", "sat")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	t.Setenv("TMUX_TMPDIR", sockDir)
	t.Setenv("TMUX", "")
	config, work := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	if err := os.Mkdir(filepath.Join(config, "sessions"), 0o750); err != nil {
		t.Fatal(err)
	}
	pane := func(args ...string) (id, pid string) {
		t.Helper()
		args = append(args, "-P", "-F", "#{pane_id} #{pane_pid}", "-c", work, "exec bash -c 'exec -a claude sleep 60'")
		out, err := exec.Command("tmux", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux: %v: %s", err, out)
		}
		f := strings.Fields(string(out))
		return f[0], f[1]
	}
	p1, pid1 := pane("-f", "/dev/null", "new-session", "-d")
	t.Cleanup(func() { _ = exec.Command("tmux", "kill-server").Run() })
	p2, pid2 := pane("split-window", "-d")
	for sid, pid := range map[string]string{"aaa": pid1, "bbb": pid2} {
		rec := fmt.Sprintf(`{"pid":%s,"sessionId":%q,"cwd":%q,"status":"idle"}`, pid, sid, work)
		if err := os.WriteFile(filepath.Join(config, "sessions", pid+".json"), []byte(rec), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Each pane execs a few times before it looks like a claude.
	deadline := time.Now().Add(5 * time.Second)
	for _, c := range []struct{ sid, want string }{{"aaa", p1}, {"bbb", p2}, {"ccc", ""}} {
		got := FindTmuxPane(c.sid, work)
		for got != c.want && time.Now().Before(deadline) {
			time.Sleep(50 * time.Millisecond)
			got = FindTmuxPane(c.sid, work)
		}
		if got != c.want {
			t.Errorf("FindTmuxPane(%q) = %q, want %q", c.sid, got, c.want)
		}
	}
}
