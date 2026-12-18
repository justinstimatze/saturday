package harness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	acp "github.com/coder/acp-go-sdk"
)

// ACPConfig configures an ACP adapter: one agent process, any number of
// sessions inside it.
type ACPConfig struct {
	Name    string   // adapter name, e.g. "agy"
	Command []string // agent command, e.g. {"agy", "acp", "--sandbox"}
	Dir     string   // working directory for the agent process; defaults to the current one
	Env     []string // extra KEY=VALUE entries
	Policy  PermissionPolicy
	// Stderr, if set, also receives the agent's stderr.
	Stderr io.Writer
	// QueueDepth bounds queued prompts per session; default 64.
	QueueDepth int
}

// ACP is the Harness adapter for agents that speak the Agent Client Protocol.
type ACP struct {
	cfg  ACPConfig
	cmd  *exec.Cmd
	conn *acp.ClientSideConnection

	stderr *tailBuffer
	dead   chan struct{}

	mu        sync.Mutex
	sessions  map[SessionID]*acpSession
	closed    bool
	AgentInfo string
}

var _ Harness = (*ACP)(nil)

// StartACP spawns the agent and performs the ACP initialize handshake.
func StartACP(ctx context.Context, cfg ACPConfig) (*ACP, error) {
	if len(cfg.Command) == 0 {
		return nil, errors.New("harness: empty agent command")
	}
	if cfg.Policy == nil {
		cfg.Policy = PolicyDeny
	}
	if cfg.QueueDepth <= 0 {
		cfg.QueueDepth = 64
	}
	cmd := exec.Command(cfg.Command[0], cfg.Command[1:]...)
	cmd.Dir = cfg.Dir
	// The agent loads other tools' plugins and would expand this variable in
	// their hooks; ours would break them.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "CLAUDE_PLUGIN_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, cfg.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	tail := &tailBuffer{max: 8 << 10}
	var errw io.Writer = tail
	if cfg.Stderr != nil {
		errw = io.MultiWriter(tail, cfg.Stderr)
	}
	cmd.Stderr = errw
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("harness: start %s: %w", cfg.Command[0], err)
	}
	a := &ACP{cfg: cfg, cmd: cmd, stderr: tail, dead: make(chan struct{}), sessions: map[SessionID]*acpSession{}}
	a.conn = acp.NewClientSideConnection(&acpClient{a: a}, stdin, stdout)
	go func() {
		_ = cmd.Wait()
		a.markDead()
	}()
	go func() {
		<-a.conn.Done()
		a.markDead()
	}()

	ictx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	resp, err := a.conn.Initialize(ictx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientCapabilities: acp.ClientCapabilities{
			// No client-side file or terminal services: the agent does its own.
			Fs:       acp.FileSystemCapabilities{},
			Terminal: false,
		},
		ClientInfo: &acp.Implementation{Name: "saturday-harness", Version: "0"},
	})
	if err != nil {
		a.kill()
		return nil, fmt.Errorf("harness: initialize: %w%s", err, a.stderrNote())
	}
	if resp.AgentInfo != nil {
		a.AgentInfo = resp.AgentInfo.Name + " " + resp.AgentInfo.Version
	}
	return a, nil
}

func (a *ACP) Name() string { return a.cfg.Name }

func (a *ACP) stderrNote() string {
	if s := strings.TrimSpace(a.stderr.String()); s != "" {
		return "\nagent stderr:\n" + s
	}
	return ""
}

// StderrTail returns the last few KiB the agent wrote to stderr.
func (a *ACP) StderrTail() string { return a.stderr.String() }

// Dead is closed when the agent process or its connection has gone.
func (a *ACP) Dead() <-chan struct{} { return a.dead }

func (a *ACP) markDead() {
	a.mu.Lock()
	select {
	case <-a.dead:
		a.mu.Unlock()
		return
	default:
	}
	close(a.dead)
	ss := make([]*acpSession, 0, len(a.sessions))
	for _, s := range a.sessions {
		ss = append(ss, s)
	}
	a.mu.Unlock()
	for _, s := range ss {
		s.die()
	}
}

func (a *ACP) kill() {
	if a.cmd.Process != nil {
		_ = syscall.Kill(-a.cmd.Process.Pid, syscall.SIGTERM)
		go func(p int) {
			time.Sleep(3 * time.Second)
			_ = syscall.Kill(-p, syscall.SIGKILL)
		}(a.cmd.Process.Pid)
	}
}

func (a *ACP) session(id SessionID) (*acpSession, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[id]
	if s == nil {
		return nil, fmt.Errorf("harness: no session %q", id)
	}
	return s, nil
}

// Open creates a session in opts.Cwd.
func (a *ACP) Open(ctx context.Context, opts OpenOptions) (SessionInfo, error) {
	select {
	case <-a.dead:
		return SessionInfo{}, ErrDead
	default:
	}
	req := acp.NewSessionRequest{Cwd: opts.Cwd, McpServers: []acp.McpServer{}}
	for _, m := range opts.MCPServers {
		env := []acp.EnvVariable{}
		for k, v := range m.Env {
			env = append(env, acp.EnvVariable{Name: k, Value: v})
		}
		args := m.Args
		if args == nil {
			args = []string{}
		}
		req.McpServers = append(req.McpServers, acp.McpServer{Stdio: &acp.McpServerStdio{
			Name: m.Name, Command: m.Command, Args: args, Env: env,
		}})
	}
	if opts.SystemAppend != "" {
		// Antigravity's documented extension; other agents ignore unknown _meta.
		raw, _ := json.Marshal(map[string]any{"systemPrompt": map[string]any{"append": opts.SystemAppend}})
		req.Meta = acp.Meta{"antigravity": raw}
	}
	resp, err := a.conn.NewSession(ctx, req)
	if err != nil {
		return SessionInfo{}, fmt.Errorf("harness: session/new: %w%s", err, a.stderrNote())
	}
	info := SessionInfo{ID: SessionID(resp.SessionId), Cwd: opts.Cwd}
	var modelOpt *acp.SessionConfigOptionSelect
	for _, o := range resp.ConfigOptions {
		if o.Select == nil {
			continue
		}
		isModel := string(o.Select.Id) == "model" ||
			(o.Select.Category != nil && *o.Select.Category == acp.SessionConfigOptionCategoryModel)
		if isModel {
			modelOpt = o.Select
		}
	}
	if modelOpt != nil {
		info.Model = string(modelOpt.CurrentValue)
		info.Models = selectValues(modelOpt)
		if opts.Model != "" && opts.Model != info.Model {
			found := false
			for _, v := range info.Models {
				found = found || v == opts.Model
			}
			if !found {
				return SessionInfo{}, fmt.Errorf("harness: model %q not offered; agent offers %v", opts.Model, info.Models)
			}
			_, err := a.conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
				ValueId: &acp.SetSessionConfigOptionValueId{
					SessionId: resp.SessionId, ConfigId: modelOpt.Id, Value: acp.SessionConfigValueId(opts.Model),
				}})
			if err != nil {
				return SessionInfo{}, fmt.Errorf("harness: select model %q: %w", opts.Model, err)
			}
			info.Model = opts.Model
		}
	} else if opts.Model != "" {
		return SessionInfo{}, errors.New("harness: agent offers no model option to select")
	}

	s := &acpSession{
		a: a, id: info.ID, cwd: opts.Cwd, state: StateIdle,
		queue: make(chan job, a.cfg.QueueDepth), subs: map[int]chan Event{},
	}
	a.mu.Lock()
	a.sessions[info.ID] = s
	a.mu.Unlock()
	go s.run()
	return info, nil
}

func selectValues(o *acp.SessionConfigOptionSelect) []string {
	var out []string
	if o.Options.Ungrouped != nil {
		for _, v := range *o.Options.Ungrouped {
			out = append(out, string(v.Value))
		}
	}
	if o.Options.Grouped != nil {
		for _, g := range *o.Options.Grouped {
			for _, v := range g.Options {
				out = append(out, string(v.Value))
			}
		}
	}
	return out
}

func (a *ACP) Inject(id SessionID, text string) (int, error) {
	s, err := a.session(id)
	if err != nil {
		return 0, err
	}
	return s.inject(text)
}

func (a *ACP) Observe(id SessionID) (<-chan Event, func(), error) {
	s, err := a.session(id)
	if err != nil {
		return nil, nil, err
	}
	ch, cancel := s.subscribe()
	return ch, cancel, nil
}

func (a *ACP) State(id SessionID) (State, error) {
	s, err := a.session(id)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state, nil
}

func (a *ACP) Usage(id SessionID) (Usage, error) {
	s, err := a.session(id)
	if err != nil {
		return Usage{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.usage, nil
}

func (a *ACP) Cancel(id SessionID) error {
	s, err := a.session(id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.state == StateDead {
		s.mu.Unlock()
		return ErrDead
	}
	// Drop what is queued, then ask the agent to stop the running turn.
	for drained := false; !drained; {
		select {
		case <-s.queue:
		default:
			drained = true
		}
	}
	s.mu.Unlock()
	return a.conn.Cancel(context.Background(), acp.CancelNotification{SessionId: acp.SessionId(id)})
}

// Close ends every session and stops the agent process group.
func (a *ACP) Close() error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	a.mu.Unlock()
	a.kill()
	select {
	case <-a.dead:
	case <-time.After(5 * time.Second):
	}
	return nil
}

// ---- session ----

type job struct {
	turn int
	text string
}

type acpSession struct {
	a     *ACP
	id    SessionID
	cwd   string
	queue chan job

	mu      sync.Mutex
	state   State
	usage   Usage
	turn    int // last turn number handed out
	running int // turn number running, 0 when none
	nextSub int
	subs    map[int]chan Event
	// toolKinds remembers each tool call's kind: updates may omit it.
	toolKinds map[string]string
	dying     bool
}

func (s *acpSession) inject(text string) (int, error) {
	s.mu.Lock()
	if s.state == StateDead {
		s.mu.Unlock()
		return 0, ErrDead
	}
	s.turn++
	j := job{turn: s.turn, text: text}
	select {
	case s.queue <- j:
		s.mu.Unlock()
		return j.turn, nil
	default:
		s.turn--
		s.mu.Unlock()
		return 0, ErrQueueFull
	}
}

func (s *acpSession) subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 512)
	s.mu.Lock()
	id := s.nextSub
	s.nextSub++
	s.subs[id] = ch
	dead := s.state == StateDead
	s.mu.Unlock()
	if dead {
		ch <- Event{Time: time.Now(), Session: s.id, Kind: KindState, State: StateDead}
	}
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.mu.Lock()
			if c, ok := s.subs[id]; ok {
				delete(s.subs, id)
				close(c)
			}
			s.mu.Unlock()
		})
	}
}

// emit delivers e to every subscriber, dropping it for a full channel.
// Callers must not hold s.mu.
func (s *acpSession) emit(e Event) {
	e.Time = time.Now()
	e.Session = s.id
	s.mu.Lock()
	if e.Turn == 0 {
		e.Turn = s.running
	}
	for _, c := range s.subs {
		select {
		case c <- e:
		default:
		}
	}
	s.mu.Unlock()
}

func (s *acpSession) setState(st State) {
	s.mu.Lock()
	if s.state == st || s.state == StateDead {
		s.mu.Unlock()
		return
	}
	s.state = st
	s.mu.Unlock()
	s.emit(Event{Kind: KindState, State: st})
}

func (s *acpSession) die() {
	s.mu.Lock()
	if s.dying {
		s.mu.Unlock()
		return
	}
	s.dying = true
	s.mu.Unlock()
	s.setState(StateDead)
	if tail := strings.TrimSpace(s.a.stderr.String()); tail != "" {
		s.emit(Event{Kind: KindError, Text: "agent exited; stderr tail: " + tail})
	}
}

// run executes queued prompts one at a time.
func (s *acpSession) run() {
	for {
		select {
		case <-s.a.dead:
			s.die()
			return
		case j := <-s.queue:
			s.runTurn(j)
		}
	}
}

func (s *acpSession) runTurn(j job) {
	s.mu.Lock()
	s.running = j.turn
	s.mu.Unlock()
	s.emit(Event{Kind: KindPrompt, Text: j.text, Turn: j.turn})
	s.setState(StateWorking)
	resp, err := s.a.conn.Prompt(context.Background(), acp.PromptRequest{
		SessionId: acp.SessionId(s.id),
		Prompt:    []acp.ContentBlock{acp.TextBlock(j.text)},
	})
	select {
	case <-s.a.dead:
		s.die()
		return
	default:
	}
	if err != nil {
		s.emit(Event{Kind: KindError, Turn: j.turn, Text: err.Error()})
		s.emit(Event{Kind: KindStop, Turn: j.turn, StopReason: "error"})
	} else {
		s.mu.Lock()
		s.usage.Turns++
		var last int64
		if u := resp.Usage; u != nil {
			s.usage.InputTokens += u.InputTokens
			s.usage.OutputTokens += u.OutputTokens
			s.usage.TotalTokens += u.TotalTokens
			last = u.TotalTokens
			if u.CachedReadTokens != nil {
				s.usage.CachedRead += *u.CachedReadTokens
			}
			if u.CachedWriteTokens != nil {
				s.usage.CachedWrite += *u.CachedWriteTokens
			}
			if u.ThoughtTokens != nil {
				s.usage.ThoughtTokens += *u.ThoughtTokens
			}
		}
		s.usage.LastTurnTokens = last
		snap := s.usage
		s.mu.Unlock()
		s.emit(Event{Kind: KindUsage, Turn: j.turn, Usage: &snap, Text: UsageTurnEnd})
		s.emit(Event{Kind: KindStop, Turn: j.turn, StopReason: string(resp.StopReason)})
	}
	s.mu.Lock()
	s.running = 0
	s.mu.Unlock()
	s.setState(StateIdle)
}

// ---- client side (agent -> us) ----

type acpClient struct{ a *ACP }

func (c *acpClient) lookup(id acp.SessionId) *acpSession {
	c.a.mu.Lock()
	defer c.a.mu.Unlock()
	return c.a.sessions[SessionID(id)]
}

func (c *acpClient) SessionUpdate(_ context.Context, n acp.SessionNotification) error {
	s := c.lookup(n.SessionId)
	if s == nil {
		return nil
	}
	u := n.Update
	switch {
	case u.AgentMessageChunk != nil:
		if t := u.AgentMessageChunk.Content.Text; t != nil && t.Text != "" {
			s.emit(Event{Kind: KindText, Text: t.Text})
		}
	case u.AgentThoughtChunk != nil:
		if t := u.AgentThoughtChunk.Content.Text; t != nil && t.Text != "" {
			s.emit(Event{Kind: KindThought, Text: t.Text})
		}
	case u.ToolCall != nil:
		tc := u.ToolCall
		s.rememberKind(string(tc.ToolCallId), string(tc.Kind))
		s.emit(Event{Kind: KindTool, Tool: &ToolEvent{
			ID: string(tc.ToolCallId), Title: tc.Title, Kind: string(tc.Kind), Status: string(tc.Status)}})
	case u.ToolCallUpdate != nil:
		tu := u.ToolCallUpdate
		te := &ToolEvent{ID: string(tu.ToolCallId)}
		te.Title, _ = tu.Title.Value()
		k, ok := tu.Kind.Value()
		if ok {
			s.rememberKind(te.ID, string(k))
		}
		te.Kind = s.kindOf(te.ID)
		st, _ := tu.Status.Value()
		te.Status = string(st)
		s.emit(Event{Kind: KindTool, Tool: te})
	case u.UsageUpdate != nil:
		uu := u.UsageUpdate
		s.mu.Lock()
		s.usage.ContextUsed, s.usage.ContextSize = uu.Used, uu.Size
		if uu.Cost != nil {
			s.usage.Cost, s.usage.CostCurrency = uu.Cost.Amount, uu.Cost.Currency
		}
		snap := s.usage
		s.mu.Unlock()
		s.emit(Event{Kind: KindUsage, Usage: &snap})
	case u.Notice != nil:
		txt := u.Notice.Title
		if u.Notice.Description != nil {
			txt += ": " + *u.Notice.Description
		}
		s.emit(Event{Kind: KindNotice, Text: txt})
	}
	return nil
}

func (s *acpSession) rememberKind(id, kind string) {
	if kind == "" {
		return
	}
	s.mu.Lock()
	if s.toolKinds == nil {
		s.toolKinds = map[string]string{}
	}
	s.toolKinds[id] = kind
	s.mu.Unlock()
}

func (s *acpSession) kindOf(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.toolKinds[id]
}

func (c *acpClient) RequestPermission(_ context.Context, p acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	cancelled := acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{
		Cancelled: &acp.RequestPermissionOutcomeCancelled{}}}
	s := c.lookup(p.SessionId)
	if s == nil {
		return cancelled, nil
	}
	tc := p.ToolCall
	req := PermissionRequest{Session: s.id, Cwd: s.cwd}
	req.Title, _ = tc.Title.Value()
	if k, ok := tc.Kind.Value(); ok {
		req.Kind = string(k)
	} else {
		req.Kind = s.kindOf(string(tc.ToolCallId))
	}
	if locs, ok := tc.Locations.Value(); ok {
		for _, l := range locs {
			req.Paths = append(req.Paths, l.Path)
		}
	}
	if raw, ok := tc.RawInput.Value(); ok {
		req.RawInput = raw
		req.Paths = append(req.Paths, pathsFromRaw(raw)...)
	}
	req.Paths = dedupe(req.Paths)
	s.setState(StateWaitingPermission)
	d := c.a.cfg.Policy(req)
	s.emit(Event{Kind: KindPermission, Permission: &PermissionEvent{
		Title: req.Title, Kind: req.Kind, Paths: req.Paths, Allowed: d.Allow, Reason: d.Reason}})
	s.setState(StateWorking)

	want := []acp.PermissionOptionKind{acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways}
	if d.Allow {
		// Never "always": a standing grant would outlive the policy check.
		want = []acp.PermissionOptionKind{acp.PermissionOptionKindAllowOnce}
	}
	for _, w := range want {
		for _, o := range p.Options {
			if o.Kind == w {
				return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{
					Selected: &acp.RequestPermissionOutcomeSelected{OptionId: o.OptionId}}}, nil
			}
		}
	}
	return cancelled, nil
}

func (c *acpClient) CreateElicitation(_ context.Context, p acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	// The agent asks the user a question. Nobody is attached to answer, so
	// say so, and decline.
	for _, s := range c.snapshotSessions() {
		s.setState(StateWaitingInput)
		s.emit(Event{Kind: KindNotice, Text: "agent asked for input; declined"})
		s.setState(StateWorking)
	}
	return acp.CreateElicitationResponse{Decline: &acp.CreateElicitationDecline{Action: "decline"}}, nil
}

func (c *acpClient) snapshotSessions() []*acpSession {
	c.a.mu.Lock()
	defer c.a.mu.Unlock()
	var out []*acpSession
	for _, s := range c.a.sessions {
		s.mu.Lock()
		if s.running != 0 {
			out = append(out, s)
		}
		s.mu.Unlock()
	}
	return out
}

func (c *acpClient) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return nil
}

var errNoClientServices = errors.New("client offers no file or terminal services")

func (c *acpClient) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, errNoClientServices
}
func (c *acpClient) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, errNoClientServices
}
func (c *acpClient) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, errNoClientServices
}
func (c *acpClient) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, errNoClientServices
}
func (c *acpClient) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, errNoClientServices
}
func (c *acpClient) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, errNoClientServices
}
func (c *acpClient) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, errNoClientServices
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf bytes.Buffer
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf.Write(p)
	if over := t.buf.Len() - t.max; over > 0 {
		t.buf.Next(over)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.buf.String()
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range in {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}
