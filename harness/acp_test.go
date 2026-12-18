package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// collect reads events until pred matches one, failing on timeout.
func collect(t *testing.T, ch <-chan Event, pred func(Event) bool) []Event {
	t.Helper()
	var got []Event
	timeout := time.After(10 * time.Second)
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatalf("event stream closed; got %+v", got)
			}
			got = append(got, e)
			if pred(e) {
				return got
			}
		case <-timeout:
			t.Fatalf("timed out; got %+v", got)
		}
	}
}

func isStop(e Event) bool { return e.Kind == KindStop }

func textOf(evs []Event) string {
	var b strings.Builder
	for _, e := range evs {
		if e.Kind == KindText {
			b.WriteString(e.Text)
		}
	}
	return b.String()
}

func open(t *testing.T, a *ACP, o OpenOptions) SessionInfo {
	t.Helper()
	if o.Cwd == "" {
		o.Cwd = t.TempDir()
	}
	info, err := a.Open(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestInitNewPromptStreamAndPersist(t *testing.T) {
	a := startFake(t, PolicyDeny)
	if a.AgentInfo != "fake 1" {
		t.Errorf("agent info %q", a.AgentInfo)
	}
	info := open(t, a, OpenOptions{MCPServers: []MCPServer{{Name: "d", Command: "x", Env: map[string]string{"K": "V"}}}})
	if info.Model != "fake-1" || len(info.Models) != 2 {
		t.Errorf("model info %+v", info)
	}
	ch, cancel, err := a.Observe(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	if st, _ := a.State(info.ID); st != StateIdle {
		t.Errorf("initial state %s", st)
	}

	turn, err := a.Inject(info.ID, "hello")
	if err != nil || turn != 1 {
		t.Fatalf("inject: %d %v", turn, err)
	}
	evs := collect(t, ch, isStop)
	if got := textOf(evs); got != "hi there n=1 mcp=1" {
		t.Errorf("text %q", got)
	}
	var sawWorking, sawTool, sawUsage bool
	for _, e := range evs {
		sawWorking = sawWorking || (e.Kind == KindState && e.State == StateWorking)
		sawTool = sawTool || (e.Kind == KindTool && e.Tool.Status == "completed" && e.Tool.Kind == "read")
		sawUsage = sawUsage || (e.Kind == KindUsage && e.Usage.TotalTokens == 15)
	}
	if !sawWorking || !sawTool || !sawUsage {
		t.Errorf("working=%v tool=%v usage=%v in %+v", sawWorking, sawTool, sawUsage, evs)
	}
	collect(t, ch, func(e Event) bool { return e.Kind == KindState && e.State == StateIdle })

	// Second prompt in the same session reaches the same agent state.
	if _, err := a.Inject(info.ID, "hello"); err != nil {
		t.Fatal(err)
	}
	evs = collect(t, ch, isStop)
	if got := textOf(evs); got != "hi there n=2 mcp=1" {
		t.Errorf("second turn text %q", got)
	}
	u, _ := a.Usage(info.ID)
	if u.Turns != 2 || u.TotalTokens != 30 || u.InputTokens != 20 || u.ContextUsed != 123 || u.ContextSize != 1000 {
		t.Errorf("usage %+v", u)
	}
}

func TestModelSelection(t *testing.T) {
	a := startFake(t, PolicyDeny)
	info := open(t, a, OpenOptions{Model: "fake-2"})
	if info.Model != "fake-2" {
		t.Errorf("model %q", info.Model)
	}
	if _, err := a.Open(t.Context(), OpenOptions{Cwd: t.TempDir(), Model: "nope"}); err == nil {
		t.Error("unknown model accepted")
	}
}

func TestPermissionPolicyEndToEnd(t *testing.T) {
	dir := t.TempDir()
	a := startFake(t, PolicyCwd(false))
	info := open(t, a, OpenOptions{Cwd: dir})
	ch, cancel, _ := a.Observe(info.ID)
	defer cancel()

	run := func(prompt string) []Event {
		if _, err := a.Inject(info.ID, prompt); err != nil {
			t.Fatal(err)
		}
		return collect(t, ch, isStop)
	}
	evs := run("perm:edit:" + filepath.Join(dir, "a.txt"))
	if got := textOf(evs); got != "outcome=once" { // allow_once, never the always option
		t.Errorf("inside cwd: %q", got)
	}
	var sawWaiting bool
	for _, e := range evs {
		sawWaiting = sawWaiting || (e.Kind == KindState && e.State == StateWaitingPermission)
	}
	if !sawWaiting {
		t.Error("no waiting_permission state")
	}
	evs = run("perm:edit:/etc/passwd")
	if got := textOf(evs); got != "outcome=no" {
		t.Errorf("outside cwd: %q", got)
	}
	var denied *PermissionEvent
	for _, e := range evs {
		if e.Kind == KindPermission {
			denied = e.Permission
		}
	}
	if denied == nil || denied.Allowed || !strings.Contains(denied.Reason, "outside") {
		t.Errorf("permission event %+v", denied)
	}
}

func TestPolicyCwdTable(t *testing.T) {
	dir := t.TempDir()
	extra := t.TempDir()
	link := filepath.Join(dir, "escape")
	if err := os.Symlink("/etc", link); err != nil {
		t.Fatal(err)
	}
	p := PolicyCwd(false, extra)
	cases := []struct {
		name string
		r    PermissionRequest
		want bool
	}{
		{"read anywhere", PermissionRequest{Cwd: dir, Kind: "read", Paths: []string{"/etc/hosts"}}, true},
		{"edit inside", PermissionRequest{Cwd: dir, Kind: "edit", Paths: []string{dir + "/x/y.go"}}, true},
		{"edit relative", PermissionRequest{Cwd: dir, Kind: "edit", Paths: []string{"x.go"}}, true},
		{"edit dotdot", PermissionRequest{Cwd: dir, Kind: "edit", Paths: []string{dir + "/../other"}}, false},
		{"edit outside", PermissionRequest{Cwd: dir, Kind: "edit", Paths: []string{"/tmp/zzz"}}, false},
		{"edit via symlink", PermissionRequest{Cwd: dir, Kind: "edit", Paths: []string{link + "/passwd"}}, false},
		{"edit allowed extra", PermissionRequest{Cwd: dir, Kind: "edit", Paths: []string{extra + "/f"}}, true},
		{"edit no path", PermissionRequest{Cwd: dir, Kind: "edit"}, false},
		{"edit mixed", PermissionRequest{Cwd: dir, Kind: "delete", Paths: []string{dir + "/a", "/etc/b"}}, false},
		{"home tilde", PermissionRequest{Cwd: dir, Kind: "edit", Paths: []string{"~/x"}}, false},
		{"execute", PermissionRequest{Cwd: dir, Kind: "execute"}, true},
		{"switch_mode", PermissionRequest{Cwd: dir, Kind: "switch_mode"}, false},
		{"unlabelled with outside path", PermissionRequest{Cwd: dir, Paths: []string{"/etc/x"}}, false},
	}
	for _, c := range cases {
		if got := p(c.r).Allow; got != c.want {
			t.Errorf("%s: allow=%v want %v", c.name, got, c.want)
		}
	}
	if PolicyCwd(true)(PermissionRequest{Cwd: dir, Kind: "execute"}).Allow {
		t.Error("deny-exec allowed execute")
	}
	got := pathsFromRaw([]byte(`{"TargetFile":"/a/b","Nested":[{"file_path":"c"}],"Command":"ls /x"}`))
	if len(got) != 2 {
		t.Errorf("raw paths %v", got)
	}
}

func TestCancelDropsQueue(t *testing.T) {
	a := startFake(t, PolicyDeny)
	info := open(t, a, OpenOptions{})
	ch, cancel, _ := a.Observe(info.ID)
	defer cancel()
	a.Inject(info.ID, "slow")
	a.Inject(info.ID, "hello") // queued behind the slow turn
	collect(t, ch, func(e Event) bool { return e.Kind == KindState && e.State == StateWorking })
	if err := a.Cancel(info.ID); err != nil {
		t.Fatal(err)
	}
	evs := collect(t, ch, isStop)
	if last := evs[len(evs)-1]; last.StopReason != "cancelled" {
		t.Errorf("stop %+v", last)
	}
	collect(t, ch, func(e Event) bool { return e.Kind == KindState && e.State == StateIdle })
	// The queued prompt never ran: the next hello is the agent's first.
	a.Inject(info.ID, "hello")
	evs = collect(t, ch, isStop)
	if got := textOf(evs); !strings.Contains(got, "n=2 ") { // slow was n=1; dropped hello never ran
		t.Errorf("text %q", got)
	}
}

func TestDeadAgent(t *testing.T) {
	a := startFake(t, PolicyDeny)
	info := open(t, a, OpenOptions{})
	ch, cancel, _ := a.Observe(info.ID)
	defer cancel()
	a.Inject(info.ID, "die")
	evs := collect(t, ch, func(e Event) bool { return e.Kind == KindState && e.State == StateDead })
	_ = evs
	if st, _ := a.State(info.ID); st != StateDead {
		t.Errorf("state %s", st)
	}
	if _, err := a.Inject(info.ID, "hello"); err != ErrDead {
		t.Errorf("inject after death: %v", err)
	}
	if _, err := a.Open(context.Background(), OpenOptions{Cwd: "/"}); err != ErrDead {
		t.Errorf("open after death: %v", err)
	}
	if !strings.Contains(a.StderrTail(), "dying on request") {
		t.Errorf("stderr tail %q", a.StderrTail())
	}
	// A late observer learns the session is dead at once.
	ch2, cancel2, _ := a.Observe(info.ID)
	defer cancel2()
	collect(t, ch2, func(e Event) bool { return e.State == StateDead })
}

func TestControlSocket(t *testing.T) {
	a := startFake(t, PolicyDeny)
	info := open(t, a, OpenOptions{})
	sock := filepath.Join(t.TempDir(), "s.sock")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go Serve(ctx, a, info.ID, sock)
	for i := 0; i < 100; i++ {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	c := Client{Path: sock}
	var seen string
	reason, err := c.SendAndWait("hello", func(e Event) {
		if e.Kind == KindText {
			seen += e.Text
		}
	})
	if err != nil || reason != "end_turn" || seen != "hi there n=1 mcp=0" {
		t.Fatalf("send: %q %q %v", reason, seen, err)
	}
	turn, err := c.Inject("hello")
	if err != nil || turn != 2 {
		t.Fatalf("inject: %d %v", turn, err)
	}
	for i := 0; ; i++ {
		r, err := c.Status()
		if err != nil {
			t.Fatal(err)
		}
		if r.State == StateIdle && r.Usage.Turns == 2 {
			break
		}
		if i > 200 {
			t.Fatalf("never settled: %+v", r)
		}
		time.Sleep(25 * time.Millisecond)
	}
	// A second server on a live socket is refused.
	if err := Serve(t.Context(), a, info.ID, sock); err == nil {
		t.Error("second Serve on a live socket succeeded")
	}
}
