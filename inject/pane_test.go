package inject

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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
		n, err := strconv.Atoi(pid)
		if err != nil {
			t.Fatal(err)
		}
		rec := fmt.Sprintf(`{"pid":%s,"procStart":%q,"sessionId":%q,"cwd":%q,"status":"idle"}`, pid, startTime(t, n), sid, work)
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

// tmuxFakes starts a private tmux server and points session records at a
// temporary config dir. run opens a pane on a shell command; record writes a
// session record for pid, with start overriding the real start time.
func tmuxFakes(t *testing.T) (work string, run func(sh string) (id string, pid int), record func(pid int, sid, start string)) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	sockDir, err := os.MkdirTemp("", "sat")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	t.Setenv("TMUX_TMPDIR", sockDir)
	t.Setenv("TMUX", "")
	config := t.TempDir()
	work = t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	if err := os.Mkdir(filepath.Join(config, "sessions"), 0o750); err != nil {
		t.Fatal(err)
	}
	started := false
	run = func(sh string) (string, int) {
		t.Helper()
		args := []string{"-f", "/dev/null", "new-session", "-d"}
		if started {
			args = []string{"split-window", "-d"}
		}
		args = append(args, "-P", "-F", "#{pane_id} #{pane_pid}", "-c", work, "exec bash -c '"+sh+"'")
		out, err := exec.Command("tmux", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux: %v: %s", err, out)
		}
		if !started {
			started = true
			t.Cleanup(func() { _ = exec.Command("tmux", "kill-server").Run() })
		}
		f := strings.Fields(string(out))
		pid, err := strconv.Atoi(f[1])
		if err != nil {
			t.Fatal(err)
		}
		return f[0], pid
	}
	record = func(pid int, sid, start string) {
		t.Helper()
		if start == "" {
			start = startTime(t, pid)
		}
		rec := fmt.Sprintf(`{"pid":%d,"sessionId":%q,"procStart":%q}`, pid, sid, start)
		if err := os.WriteFile(filepath.Join(config, "sessions", strconv.Itoa(pid)+".json"), []byte(rec), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return work, run, record
}

// startTime is field 22 of /proc/<pid>/stat, what Claude Code calls procStart.
func startTime(t *testing.T, pid int) string {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	return strings.Fields(s[strings.LastIndex(s, ")")+1:])[19]
}

// waitArgv waits for a process under root whose argv[0] is name.
func waitArgv(t *testing.T, root int, name string) int {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		for queue := []int{root}; len(queue) > 0; queue = queue[1:] {
			b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", queue[0]))
			if strings.Split(string(b), "\x00")[0] == name {
				return queue[0]
			}
			queue = append(queue, readChildPIDs(queue[0])...)
		}
	}
	t.Fatalf("no %q process under %d", name, root)
	return 0
}

const fakeClaude = "exec -a claude sleep 60"

func TestFindTmuxPaneRefusesDoubtfulPanes(t *testing.T) {
	find := func(t *testing.T, sid, cwd, want string) {
		t.Helper()
		if got := FindTmuxPane(sid, cwd); got != want {
			t.Errorf("FindTmuxPane(%q) = %q, want %q", sid, got, want)
		}
	}

	t.Run("a record left by an earlier process with this pid", func(t *testing.T) {
		work, run, record := tmuxFakes(t)
		_, pid := run(fakeClaude)
		waitArgv(t, pid, "claude")
		record(pid, "aaa", "1")
		find(t, "aaa", work, "")
	})

	t.Run("a half-written record is not a missing one", func(t *testing.T) {
		work, run, record := tmuxFakes(t)
		_, pid := run(fakeClaude)
		waitArgv(t, pid, "claude")
		record(pid, "bbb", "")
		if err := os.Truncate(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "sessions", strconv.Itoa(pid)+".json"), 20); err != nil {
			t.Fatal(err)
		}
		find(t, "aaa", work, "")
	})

	t.Run("claude under a wrapper that names it", func(t *testing.T) {
		work, run, record := tmuxFakes(t)
		// The wrapper's argv ends in /claude and it has no record of its own.
		id, pid := run(`exec -a wrapper bash -c "(exec -a claude sleep 60); :" /opt/bin/claude`)
		record(waitArgv(t, pid, "claude"), "bbb", "")
		find(t, "aaa", work, "")
		find(t, "bbb", work, id)
	})

	t.Run("another program with a path ending in claude", func(t *testing.T) {
		work, run, _ := tmuxFakes(t)
		_, pid := run(`exec tail -f /dev/null --pid=$$ /work/claude`)
		waitArgv(t, pid, "tail")
		find(t, "aaa", work, "")
	})

	t.Run("a suspended claude behind a shell prompt", func(t *testing.T) {
		work, run, record := tmuxFakes(t)
		_, pid := run(`set -m; (exec -a claude sleep 60) & exec -a prompt sleep 60`)
		waitArgv(t, pid, "prompt")
		record(waitArgv(t, pid, "claude"), "aaa", "")
		find(t, "aaa", work, "")
	})

	t.Run("one pane listed by two grouped tmux sessions", func(t *testing.T) {
		work, run, _ := tmuxFakes(t)
		id, pid := run(fakeClaude)
		waitArgv(t, pid, "claude")
		if out, err := exec.Command("tmux", "new-session", "-d", "-t", "0", "-s", "twin").CombinedOutput(); err != nil {
			t.Fatalf("tmux: %v: %s", err, out)
		}
		find(t, "aaa", work, id)
	})
}
