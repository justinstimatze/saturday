// Command saturday is the entry point for Saturday's harness adapters.
//
//	saturday harness run    --agent agy --cwd DIR [--session-name N] ...
//	saturday harness send   [--name N] [--wait] TEXT...
//	saturday harness status [--name N]
//	saturday harness cancel [--name N]
//	saturday harness watch  [--name N]
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"saturday/harness"
)

var version = "dev"

func main() {
	if len(os.Args) < 3 || os.Args[1] != "harness" {
		if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "version") {
			fmt.Println("saturday", version)
			return
		}
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[2] {
	case "run":
		err = cmdRun(os.Args[3:])
	case "send":
		err = cmdSend(os.Args[3:])
	case "status":
		err = cmdStatus(os.Args[3:])
	case "cancel":
		err = cmdCancel(os.Args[3:])
	case "watch":
		err = cmdWatch(os.Args[3:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "saturday harness:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage:
  saturday harness run --agent agy|vibe --cwd DIR [--session-name N] [flags]
  saturday harness send [--name N] [--wait] TEXT...   (TEXT "-" reads stdin)
  saturday harness status|cancel|watch [--name N]
run "saturday harness run -h" for the run flags.
`)
}

// stateDir is where logs live; sockets prefer the runtime dir.
func stateDir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "saturday", "harness")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".local", "state", "saturday", "harness")
}

func sockPath(name string) string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "saturday", "harness", name+".sock")
	}
	return filepath.Join(stateDir(), name+".sock")
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

// profiles maps --agent to the command that starts its ACP server.
var profiles = map[string][]string{
	"agy":  {"agy", "acp", "--sandbox"},
	"vibe": {"vibe-acp"},
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	agent := fs.String("agent", "agy", "agent profile: agy or vibe")
	agentCmd := fs.String("agent-cmd", "", "override the agent command (space separated)")
	noSandbox := fs.Bool("no-sandbox", false, "agy: do not pass --sandbox")
	cwd := fs.String("cwd", ".", "session working directory")
	name := fs.String("session-name", "", "name for the socket and log (default: directory name)")
	perms := fs.String("permissions", "cwd", "permission policy: cwd (deny writes outside cwd), deny, allow")
	denyExec := fs.Bool("deny-exec", false, "with -permissions cwd, also reject command execution")
	var allowWrite, prompts multi
	fs.Var(&allowWrite, "allow-write", "extra directory writes may touch (repeatable)")
	fs.Var(&prompts, "prompt", "initial prompt (repeatable)")
	model := fs.String("model", "", "model option value to select (default: the agent's)")
	mcpConfig := fs.String("mcp-config", "", "JSON file in .mcp.json shape: {\"mcpServers\":{name:{command,args,env}}}")
	sysAppend := fs.String("system-append", "", "text, or @FILE, appended to the agent's system prompt (agy)")
	sock := fs.String("sock", "", "control socket path (default per name)")
	logFile := fs.String("log", "", "JSONL event log (default per name); - disables")
	thoughts := fs.Bool("thoughts", false, "print reasoning chunks")
	exitOnEOF := fs.Bool("exit-on-eof", false, "exit once stdin closes and its prompts have finished")
	fs.Parse(args)

	dir, err := filepath.Abs(*cwd)
	if err != nil {
		return err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("--cwd %s is not a directory", dir)
	}
	if *name == "" {
		*name = filepath.Base(dir)
	}
	command := profiles[*agent]
	if *agentCmd != "" {
		command = strings.Fields(*agentCmd)
	}
	if command == nil {
		return fmt.Errorf("unknown agent %q; use --agent-cmd", *agent)
	}
	if *agent == "agy" && *agentCmd == "" && *noSandbox {
		command = []string{"agy", "acp"}
	}

	var policy harness.PermissionPolicy
	switch *perms {
	case "cwd":
		policy = harness.PolicyCwd(*denyExec, allowWrite...)
	case "deny":
		policy = harness.PolicyDeny
	case "allow":
		policy = harness.PolicyAllow
	default:
		return fmt.Errorf("unknown --permissions %q", *perms)
	}

	opts := harness.OpenOptions{Cwd: dir, Model: *model}
	if *mcpConfig != "" {
		if opts.MCPServers, err = loadMCP(*mcpConfig); err != nil {
			return err
		}
	}
	if strings.HasPrefix(*sysAppend, "@") {
		b, err := os.ReadFile((*sysAppend)[1:])
		if err != nil {
			return err
		}
		opts.SystemAppend = string(b)
	} else {
		opts.SystemAppend = *sysAppend
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := harness.StartACP(ctx, harness.ACPConfig{Name: *agent, Command: command, Dir: dir, Policy: policy})
	if err != nil {
		return err
	}
	defer a.Close()
	info, err := a.Open(ctx, opts)
	if err != nil {
		return err
	}
	fmt.Printf("session %s open: agent=%q model=%s cwd=%s permissions=%s\n", info.ID, a.AgentInfo, orDash(info.Model), info.Cwd, *perms)
	if len(info.Models) > 0 {
		fmt.Printf("models offered: %s\n", strings.Join(info.Models, ", "))
	}

	events, cancelObs, err := a.Observe(info.ID)
	if err != nil {
		return err
	}
	defer cancelObs()

	var logw io.Writer = io.Discard
	if *logFile != "-" {
		lp := *logFile
		if lp == "" {
			lp = filepath.Join(stateDir(), *name+".jsonl")
		}
		if err := os.MkdirAll(filepath.Dir(lp), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(lp, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		logw = f
		fmt.Printf("log: %s\n", lp)
	}
	sp := *sock
	if sp == "" {
		sp = sockPath(*name)
	}
	srvErr := make(chan error, 1)
	go func() { srvErr <- harness.Serve(ctx, a, info.ID, sp) }()
	fmt.Printf("inject: saturday harness send --name %s [--wait] \"text\"   (socket %s)\n", *name, sp)

	var (
		mu       sync.Mutex
		lastTurn int
		eof      bool
		stopped  = map[int]bool{}
		eofCh    = make(chan struct{})
	)
	inject := func(text string) {
		n, err := a.Inject(info.ID, text)
		if err != nil {
			fmt.Fprintln(os.Stderr, "inject:", err)
			return
		}
		mu.Lock()
		lastTurn = n
		mu.Unlock()
	}
	for _, p := range prompts {
		inject(p)
	}
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			switch line := strings.TrimSpace(sc.Text()); {
			case line == "":
			case line == "/cancel":
				_ = a.Cancel(info.ID)
			case line == "/status":
				st, _ := a.State(info.ID)
				u, _ := a.Usage(info.ID)
				fmt.Printf("[status] %s %s\n", st, u)
			default:
				inject(line)
			}
		}
		mu.Lock()
		eof = true
		mu.Unlock()
		close(eofCh)
	}()

	pr := &harness.Printer{W: os.Stdout, Thoughts: *thoughts}
	finished := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return *exitOnEOF && eof && (lastTurn == 0 || stopped[lastTurn])
	}
	eofWake := (<-chan struct{})(eofCh)
	for {
		select {
		case <-ctx.Done():
			fmt.Println("\nstopping")
			printFinal(a, info.ID)
			return nil
		case err := <-srvErr:
			if err != nil {
				return err
			}
		case <-eofWake:
			eofWake = nil // fire once
			if finished() {
				printFinal(a, info.ID)
				return nil
			}
		case e, ok := <-events:
			if !ok {
				return nil
			}
			pr.Print(e)
			logw.Write(e.MarshalLine())
			if e.Kind == harness.KindStop {
				mu.Lock()
				stopped[e.Turn] = true
				mu.Unlock()
				if finished() {
					printFinal(a, info.ID)
					return nil
				}
			}
			if e.Kind == harness.KindState && e.State == harness.StateDead {
				printFinal(a, info.ID)
				return fmt.Errorf("agent process died")
			}
		}
	}
}

func printFinal(a *harness.ACP, id harness.SessionID) {
	u, _ := a.Usage(id)
	fmt.Printf("final usage: %s\n", u)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

type mcpFile struct {
	MCPServers map[string]struct {
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
	} `json:"mcpServers"`
}

func loadMCP(path string) ([]harness.MCPServer, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f mcpFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var out []harness.MCPServer
	for n, s := range f.MCPServers {
		out = append(out, harness.MCPServer{Name: n, Command: os.ExpandEnv(s.Command), Args: s.Args, Env: s.Env})
	}
	return out, nil
}

// ---- client commands ----

func clientFlags(name string, args []string) (harness.Client, []string) {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	n := fs.String("name", "", "session name (default: directory name)")
	sock := fs.String("sock", "", "control socket path")
	wait := fs.Bool("wait", false, "send: stream the turn and wait for it to stop")
	fs.Parse(args)
	p := *sock
	if p == "" {
		if *n == "" {
			wd, _ := os.Getwd()
			*n = filepath.Base(wd)
		}
		p = sockPath(*n)
	}
	waitFlag = *wait
	return harness.Client{Path: p}, fs.Args()
}

var waitFlag bool

func cmdSend(args []string) error {
	c, rest := clientFlags("send", args)
	text := strings.Join(rest, " ")
	if text == "-" || text == "" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		text = strings.TrimSpace(string(b))
	}
	if text == "" {
		return fmt.Errorf("nothing to send")
	}
	if !waitFlag {
		turn, err := c.Inject(text)
		if err == nil {
			fmt.Printf("queued as turn %d\n", turn)
		}
		return err
	}
	pr := &harness.Printer{W: os.Stdout}
	reason, err := c.SendAndWait(text, pr.Print)
	if err == nil {
		fmt.Println("\nstop:", reason)
	}
	return err
}

func cmdStatus(args []string) error {
	c, _ := clientFlags("status", args)
	r, err := c.Status()
	if err != nil {
		return err
	}
	fmt.Printf("%s %s\n", r.State, r.Usage)
	return nil
}

func cmdCancel(args []string) error {
	c, _ := clientFlags("cancel", args)
	return c.Cancel()
}

func cmdWatch(args []string) error {
	c, _ := clientFlags("watch", args)
	pr := &harness.Printer{W: os.Stdout}
	return c.Observe(func(e harness.Event) bool { pr.Print(e); return true })
}
