package harness

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

// TestMain doubles as a fake ACP agent: when FAKE_ACP is set the test binary
// speaks JSON-RPC over stdio instead of running tests.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_ACP") == "1" {
		fakeAgent()
		return
	}
	os.Exit(m.Run())
}

type rpc struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
}

func fakeAgent() {
	var wmu sync.Mutex
	send := func(v any) {
		wmu.Lock()
		defer wmu.Unlock()
		b, _ := json.Marshal(v)
		fmt.Fprintf(os.Stdout, "%s\n", b)
	}
	reply := func(id json.RawMessage, result any) {
		send(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "result": result})
	}
	update := func(u map[string]any) {
		send(map[string]any{"jsonrpc": "2.0", "method": "session/update",
			"params": map[string]any{"sessionId": "s1", "update": u}})
	}
	text := func(s string) {
		update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": s}})
	}
	var (
		mu       sync.Mutex
		prompts  int
		mcpCount int
		cancelCh = make(chan struct{}, 8)
		permResp = make(chan string, 1)
	)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var m rpc
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		switch {
		case m.Method == "initialize":
			reply(m.ID, map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{},
				"agentInfo": map[string]any{"name": "fake", "version": "1"}})
		case m.Method == "session/new":
			var p struct {
				McpServers []json.RawMessage `json:"mcpServers"`
			}
			json.Unmarshal(m.Params, &p)
			mcpCount = len(p.McpServers)
			reply(m.ID, map[string]any{"sessionId": "s1", "configOptions": []any{map[string]any{
				"type": "select", "id": "model", "name": "Model", "category": "model", "currentValue": "fake-1",
				"options": []any{map[string]any{"value": "fake-1", "name": "F1"}, map[string]any{"value": "fake-2", "name": "F2"}},
			}}})
		case m.Method == "session/set_config_option":
			reply(m.ID, map[string]any{"configOptions": []any{}})
		case m.Method == "session/cancel":
			cancelCh <- struct{}{}
		case m.Method == "session/prompt":
			var p struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			}
			json.Unmarshal(m.Params, &p)
			in := p.Prompt[0].Text
			mu.Lock()
			prompts++
			n := prompts
			mu.Unlock()
			id := m.ID
			go func() {
				end := func(reason string) {
					reply(id, map[string]any{"stopReason": reason,
						"usage": map[string]any{"inputTokens": 10, "outputTokens": 5, "totalTokens": 15}})
				}
				switch {
				case in == "die":
					os.Stderr.WriteString("fake: dying on request\n")
					os.Exit(3)
				case in == "slow":
					<-cancelCh
					end("cancelled")
				case strings.HasPrefix(in, "perm:"):
					parts := strings.SplitN(in, ":", 3) // perm:<kind>:<path>
					send(map[string]any{"jsonrpc": "2.0", "id": "perm1", "method": "session/request_permission",
						"params": map[string]any{"sessionId": "s1",
							"toolCall": map[string]any{"toolCallId": "t1", "title": "touch " + parts[2], "kind": parts[1],
								"locations": []any{map[string]any{"path": parts[2]}}},
							"options": []any{
								map[string]any{"optionId": "always", "name": "Always", "kind": "allow_always"},
								map[string]any{"optionId": "once", "name": "Once", "kind": "allow_once"},
								map[string]any{"optionId": "no", "name": "No", "kind": "reject_once"},
							}}})
					text("outcome=" + <-permResp)
					end("end_turn")
				default:
					text("hi ")
					text(fmt.Sprintf("there n=%d mcp=%d", n, mcpCount))
					update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t9", "title": "read file", "kind": "read", "status": "pending"})
					update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t9", "status": "completed"})
					update(map[string]any{"sessionUpdate": "usage_update", "used": 123, "size": 1000})
					end("end_turn")
				}
			}()
		case len(m.Method) == 0 && string(m.ID) == `"perm1"`:
			var r struct {
				Outcome struct {
					Outcome  string `json:"outcome"`
					OptionID string `json:"optionId"`
				} `json:"outcome"`
			}
			json.Unmarshal(m.Result, &r)
			if r.Outcome.Outcome == "cancelled" {
				permResp <- "cancelled"
			} else {
				permResp <- r.Outcome.OptionID
			}
		}
	}
}

// startFake runs the fake agent through the real adapter.
func startFake(t *testing.T, policy PermissionPolicy) *ACP {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a, err := StartACP(t.Context(), ACPConfig{Name: "fake", Command: []string{exe}, Env: []string{"FAKE_ACP=1"}, Policy: policy})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}
