// Package harness is Saturday's in-process adapter layer: one Go interface
// (inject text into a session, observe normalized state events and usage)
// with an adapter per agent harness. The ACP adapter in acp.go drives any
// agent that speaks the Agent Client Protocol over stdio, such as `agy acp`
// or `vibe-acp`.
package harness

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// State is the fixed state machine every adapter reports (SPEC item 10).
type State string

const (
	StateIdle              State = "idle"
	StateWorking           State = "working"
	StateWaitingPermission State = "waiting_permission"
	StateWaitingInput      State = "waiting_input"
	StateDead              State = "dead"
)

// ErrDead is returned by calls on a session whose agent process has gone.
var ErrDead = errors.New("harness: agent process is dead")

// ErrQueueFull is returned by Inject when the session's prompt queue is full.
var ErrQueueFull = errors.New("harness: prompt queue full")

// SessionID names a session within one Harness.
type SessionID string

// Event kinds.
const (
	KindState      = "state"
	KindPrompt     = "prompt"     // a prompt started its turn; Text holds it
	KindText       = "text"       // agent message chunk
	KindThought    = "thought"    // agent reasoning chunk
	KindTool       = "tool"       // tool call start or update
	KindPermission = "permission" // a permission request and how it was answered
	KindUsage      = "usage"      // usage after a turn or a context update
	KindStop       = "stop"       // a turn ended; StopReason says why
	KindNotice     = "notice"
	KindError      = "error"
)

// Event is one normalized observation. Fields beyond Time, Session and Kind
// are set only for the kinds that use them.
type Event struct {
	Time       time.Time        `json:"time"`
	Session    SessionID        `json:"session"`
	Turn       int              `json:"turn,omitempty"`
	Kind       string           `json:"kind"`
	State      State            `json:"state,omitempty"`
	Text       string           `json:"text,omitempty"`
	Tool       *ToolEvent       `json:"tool,omitempty"`
	Permission *PermissionEvent `json:"permission,omitempty"`
	Usage      *Usage           `json:"usage,omitempty"`
	StopReason string           `json:"stopReason,omitempty"`
}

// ToolEvent is a tool call as the agent reports it.
type ToolEvent struct {
	ID     string `json:"id"`
	Title  string `json:"title,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Status string `json:"status,omitempty"`
}

// PermissionEvent records a session/request_permission and its answer.
type PermissionEvent struct {
	Title   string   `json:"title,omitempty"`
	Kind    string   `json:"kind,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	Allowed bool     `json:"allowed"`
	Reason  string   `json:"reason,omitempty"`
}

// Usage accumulates what the agent reports. Token counts are summed over
// finished turns; ContextUsed and ContextSize are the latest values from the
// agent's usage_update notifications; Cost is its latest cumulative figure.
type Usage struct {
	Turns          int     `json:"turns"`
	InputTokens    int64   `json:"inputTokens"`
	OutputTokens   int64   `json:"outputTokens"`
	CachedRead     int64   `json:"cachedReadTokens,omitempty"`
	CachedWrite    int64   `json:"cachedWriteTokens,omitempty"`
	ThoughtTokens  int64   `json:"thoughtTokens,omitempty"`
	TotalTokens    int64   `json:"totalTokens"`
	ContextUsed    int64   `json:"contextUsed,omitempty"`
	ContextSize    int64   `json:"contextSize,omitempty"`
	Cost           float64 `json:"cost,omitempty"`
	CostCurrency   string  `json:"costCurrency,omitempty"`
	LastTurnTokens int64   `json:"lastTurnTokens,omitempty"`
}

// UsageTurnEnd is the Text of the usage event sent when a turn finishes, as
// opposed to the context-size updates the agent streams during one.
const UsageTurnEnd = "turn_end"

// MCPServer is a stdio MCP server handed to the agent at session creation.
type MCPServer struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// OpenOptions configures a new session.
type OpenOptions struct {
	Cwd          string
	MCPServers   []MCPServer
	SystemAppend string // appended to the agent's system prompt where supported
	Model        string // config-option value to select after creation; empty keeps the default
}

// SessionInfo describes an opened session.
type SessionInfo struct {
	ID    SessionID `json:"id"`
	Cwd   string    `json:"cwd"`
	Model string    `json:"model,omitempty"`
	// Models lists the values the agent offered for its model option.
	Models []string `json:"models,omitempty"`
}

// Harness is the interface the mayor and the CLI program against.
type Harness interface {
	Name() string
	// Open creates a session. The session stays alive until Close.
	Open(ctx context.Context, opts OpenOptions) (SessionInfo, error)
	// Inject queues text as the next prompt and returns the turn number it
	// will run as. Prompts run one at a time, in order.
	Inject(id SessionID, text string) (turn int, err error)
	// Observe subscribes to the session's events. The channel closes when
	// cancel is called or the harness closes. A slow reader loses events.
	Observe(id SessionID) (events <-chan Event, cancel func(), err error)
	State(id SessionID) (State, error)
	Usage(id SessionID) (Usage, error)
	// Cancel stops the running turn and drops queued prompts.
	Cancel(id SessionID) error
	Close() error
}

// MarshalLine renders an event as one JSON line.
func (e Event) MarshalLine() []byte {
	b, _ := json.Marshal(e)
	return append(b, '\n')
}
