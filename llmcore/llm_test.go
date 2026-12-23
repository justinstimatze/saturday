package llmcore

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSONStringFieldDecoderEscapeSplitAcrossChunks(t *testing.T) {
	d := newJSONStringFieldDecoder("reply")
	var got strings.Builder
	got.WriteString(d.Feed(`"reply":"line one\`))
	got.WriteString(d.Feed(`nline two"`))
	if want := "line one\nline two"; got.String() != want {
		t.Errorf("got %q, want %q", got.String(), want)
	}
}

func TestJSONStringFieldDecoderUnicodeEscapeSplitMidSequence(t *testing.T) {
	d := newJSONStringFieldDecoder("reply")
	var got strings.Builder
	got.WriteString(d.Feed(`"reply":"\u00`))
	got.WriteString(d.Feed(`41"`))
	if want := "A"; got.String() != want {
		t.Errorf("got %q, want %q", got.String(), want)
	}
}

// TestJSONStringFieldDecoderSpaceAfterColon is the direct regression test
// for the 2026-08-25 live bug: the real Anthropic API streams tool-input
// JSON with a space after the key's colon (`"reply": "text`, confirmed via
// raw partial_json logging against a live call), not the zero-whitespace
// form (`"reply":"text`) every existing fixture in this file assumed. The
// original decoder's prefix match required the opening quote immediately
// after the colon, so it never matched real traffic — found never flipped
// true, onDelta was never called for the entire stream on every single
// call, and streamed TTS was silently silent end to end while the
// separately-decoded final reply text was always correct. This split
// mirrors the real SSE framing: the key+colon arrives in one delta, the
// space+opening-quote+value start in the next.
func TestJSONStringFieldDecoderSpaceAfterColon(t *testing.T) {
	d := newJSONStringFieldDecoder("reply")
	var got strings.Builder
	got.WriteString(d.Feed(`{"reply":`))
	got.WriteString(d.Feed(` "Core`))
	got.WriteString(d.Feed(`s spinning."}`))
	if want := "Cores spinning."; got.String() != want {
		t.Errorf("got %q, want %q", got.String(), want)
	}
}

// TestJSONStringFieldDecoderWhitespaceSplitAcrossChunks covers the
// narrower case within the same fix: the whitespace between the colon and
// the opening quote arriving as its own delta, with nothing else in it —
// Feed must return "" and wait, not give up, until the quote itself
// arrives in a later call.
func TestJSONStringFieldDecoderWhitespaceSplitAcrossChunks(t *testing.T) {
	d := newJSONStringFieldDecoder("reply")
	if got := d.Feed(`"reply":`); got != "" {
		t.Errorf("Feed after key+colon = %q, want \"\" (no value seen yet)", got)
	}
	if got := d.Feed(` `); got != "" {
		t.Errorf("Feed on whitespace-only delta = %q, want \"\"", got)
	}
	if got := d.Feed(`"hi"`); got != "hi" {
		t.Errorf("Feed after opening quote arrives = %q, want %q", got, "hi")
	}
}

func TestJSONStringFieldDecoderMultiByteUTF8SplitAcrossChunks(t *testing.T) {
	d := newJSONStringFieldDecoder("reply")
	full := `"reply":"café done"`
	// Split exactly inside é's two-byte UTF-8 encoding (0xC3 0xA9) — a
	// non-ASCII lead/continuation byte can never collide with the '"'/'\'
	// bytes this decoder treats specially, so no escape-aware handling is
	// needed for this to survive the split (see the type's doc comment).
	idx := strings.Index(full, "é")
	splitAt := idx + 1
	var got strings.Builder
	got.WriteString(d.Feed(full[:splitAt]))
	got.WriteString(d.Feed(full[splitAt:]))
	if want := "café done"; got.String() != want {
		t.Errorf("got %q, want %q", got.String(), want)
	}
}

func sseFrame(event string, data any) string {
	b, _ := json.Marshal(data)
	return "event: " + event + "\ndata: " + string(b) + "\n\n"
}

// buildSSEBody assembles a real-shaped Anthropic streaming response around
// a forced single tool_use block, carrying partialJSONChunks as successive
// input_json_delta events — the shape CachedCallStreaming parses.
func buildSSEBody(partialJSONChunks []string) string {
	var sb strings.Builder
	sb.WriteString(sseFrame("message_start", map[string]any{"type": "message_start"}))
	sb.WriteString(sseFrame("content_block_start", map[string]any{
		"type": "content_block_start", "index": 0,
		"content_block": map[string]any{"type": "tool_use", "id": "toolu_test", "name": "answer", "input": map[string]any{}},
	}))
	for _, c := range partialJSONChunks {
		sb.WriteString(sseFrame("content_block_delta", map[string]any{
			"type": "content_block_delta", "index": 0,
			"delta": map[string]any{"type": "input_json_delta", "partial_json": c},
		}))
	}
	sb.WriteString(sseFrame("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0}))
	sb.WriteString(sseFrame("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use"}}))
	sb.WriteString(sseFrame("message_stop", map[string]any{"type": "message_stop"}))
	return sb.String()
}

// withFakeAPI points the package-level apiURL var at a local httptest
// server for the duration of the test, restoring it after — the seam
// plan-check flagged as missing for testing CachedCall/CachedCallStreaming
// without a live Anthropic API dependency.
func withFakeAPI(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	orig := apiURL
	apiURL = ts.URL
	t.Cleanup(func() { apiURL = orig })
}

func TestCachedCallStreamingMiss(t *testing.T) {
	body := buildSSEBody([]string{`{"reply"`, `:"hello `, `there"}`})
	withFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		w.Write([]byte(body))
	})

	cacheDir := t.TempDir()
	var deltas []string
	out, err := CachedCallStreaming("test-key", "test-model", "sys", "user", Tool{Name: "answer"}, cacheDir, "cid-miss", "reply", nil, func(chunk string) {
		deltas = append(deltas, chunk)
	})
	if err != nil {
		t.Fatalf("CachedCallStreaming: %v", err)
	}
	if got := out["reply"]; got != "hello there" {
		t.Errorf("out[reply] = %v, want %q", got, "hello there")
	}
	if got := strings.Join(deltas, ""); got != "hello there" {
		t.Errorf("streamed deltas joined = %q, want %q", got, "hello there")
	}
	if len(deltas) < 2 {
		t.Errorf("expected multiple incremental deltas (not one final blob), got %d: %v", len(deltas), deltas)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "cid-miss.json")); err != nil {
		t.Errorf("expected cache file to be written: %v", err)
	}
}

// TestCachedCallStreamingMissRealSSEShape mirrors the exact partial_json
// framing captured live on 2026-08-25 (see
// TestJSONStringFieldDecoderSpaceAfterColon) end to end through
// CachedCallStreaming, not just the decoder in isolation — the regression
// this file's other fixtures didn't catch precisely because they all used
// the zero-whitespace form the live API doesn't actually send.
func TestCachedCallStreamingMissRealSSEShape(t *testing.T) {
	body := buildSSEBody([]string{`{"reply":`, ` "Core`, `s spinning."}`})
	withFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		w.Write([]byte(body))
	})

	cacheDir := t.TempDir()
	var deltas []string
	out, err := CachedCallStreaming("test-key", "test-model", "sys", "user", Tool{Name: "answer"}, cacheDir, "cid-real-shape", "reply", nil, func(chunk string) {
		deltas = append(deltas, chunk)
	})
	if err != nil {
		t.Fatalf("CachedCallStreaming: %v", err)
	}
	if got := out["reply"]; got != "Cores spinning." {
		t.Errorf("out[reply] = %v, want %q", got, "Cores spinning.")
	}
	if got := strings.Join(deltas, ""); got != "Cores spinning." {
		t.Errorf("streamed deltas joined = %q, want %q — this is exactly the case that reached the client as silence", got, "Cores spinning.")
	}
	if len(deltas) == 0 {
		t.Fatal("onDelta was never called — this is the exact 2026-08-25 bug: reply text correct, zero chunks streamed to TTS")
	}
}

func TestCachedCallStreamingCacheHit(t *testing.T) {
	cacheDir := t.TempDir()
	cachePath := filepath.Join(cacheDir, "cid-hit.json")
	if err := os.WriteFile(cachePath, []byte(`{"reply":"cached answer"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	withFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("HTTP should not be called on a cache hit")
	})

	var deltas []string
	out, err := CachedCallStreaming("test-key", "test-model", "sys", "user", Tool{Name: "answer"}, cacheDir, "cid-hit", "reply", nil, func(chunk string) {
		deltas = append(deltas, chunk)
	})
	if err != nil {
		t.Fatalf("CachedCallStreaming: %v", err)
	}
	if got := out["reply"]; got != "cached answer" {
		t.Errorf("out[reply] = %v, want %q", got, "cached answer")
	}
	if len(deltas) != 1 || deltas[0] != "cached answer" {
		t.Errorf("deltas = %v, want a single %q chunk", deltas, "cached answer")
	}
}

func TestCachedCallStreamingCancellation(t *testing.T) {
	body := buildSSEBody([]string{`{"reply"`, `:"hello `, `there, this keeps going`, ` for a while"}`})
	withFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "text/event-stream")
		w.Write([]byte(body))
	})

	cacheDir := t.TempDir()
	events := 0
	cancelled := func() bool {
		events++
		return events > 3
	}
	_, err := CachedCallStreaming("test-key", "test-model", "sys", "user", Tool{Name: "answer"}, cacheDir, "cid-cancel", "reply", cancelled, func(string) {})
	if err != ErrCancelled {
		t.Fatalf("err = %v, want ErrCancelled", err)
	}
	if _, statErr := os.Stat(filepath.Join(cacheDir, "cid-cancel.json")); statErr == nil {
		t.Error("cache file should not be written on a cancelled call")
	}
}

// TestCachedCallAutoTool: a model without forced tool use keeps the tool,
// made strict on the structured-outputs schema subset (objects closed,
// numeric bounds dropped), with tool_choice auto, thinking at effort low, and
// the system prompt asking for one call. The tool_use input is the result.
func TestCachedCallAutoTool(t *testing.T) {
	var got map[string]any
	withFakeAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"stop_reason":"tool_use","content":[{"type":"thinking","thinking":""},{"type":"tool_use","name":"t","input":{"text":"hi","confidence":0.9}}]}`))
	}))
	tool := Tool{Name: "t", InputSchema: map[string]any{
		"type": "object",
		"properties": map[string]any{
			"text":       map[string]any{"type": "string"},
			"confidence": map[string]any{"type": "number", "minimum": 0, "maximum": 1},
		},
		"required": []string{"text", "confidence"},
	}}
	out, err := CachedCall("k", "claude-sonnet-5-5", "sys", "u", tool, t.TempDir(), "cid")
	if err != nil {
		t.Fatal(err)
	}
	if out["text"] != "hi" {
		t.Errorf("result: got %v", out)
	}
	if tc := got["tool_choice"].(map[string]any)["type"]; tc != "auto" {
		t.Errorf("tool_choice: got %v", tc)
	}
	if _, ok := got["thinking"]; ok {
		t.Errorf("thinking sent: %v", got["thinking"])
	}
	oc := got["output_config"].(map[string]any)
	if oc["effort"] != "low" {
		t.Errorf("effort: got %v", oc["effort"])
	}
	if _, ok := oc["format"]; ok {
		t.Error("request still sends output_config.format")
	}
	sys := got["system"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(sys, "calling the t tool") {
		t.Errorf("system prompt lacks the call instruction: %q", sys)
	}
	sent := got["tools"].([]any)[0].(map[string]any)
	if sent["strict"] != true {
		t.Error("tool not strict")
	}
	schema := sent["input_schema"].(map[string]any)
	if schema["additionalProperties"] != false {
		t.Error("schema object not closed")
	}
	conf := schema["properties"].(map[string]any)["confidence"].(map[string]any)
	if _, ok := conf["minimum"]; ok {
		t.Error("numeric bound not dropped")
	}
	if tool.InputSchema["properties"].(map[string]any)["confidence"].(map[string]any)["minimum"] != 0 {
		t.Error("caller's schema was modified")
	}
}

// TestCachedCallAutoToolNoCall: with tool_choice auto the model can answer
// in text; that is an error, never a cached result.
func TestCachedCallAutoToolNoCall(t *testing.T) {
	withFakeAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"stop_reason":"end_turn","content":[{"type":"text","text":"sure"}]}`))
	}))
	dir := t.TempDir()
	tool := Tool{Name: "t", InputSchema: map[string]any{"type": "object"}}
	if _, err := CachedCall("k", "claude-sonnet-5-5", "sys", "u", tool, dir, "cid"); err == nil {
		t.Fatal("want an error when no tool_use comes back")
	}
	if _, err := os.Stat(filepath.Join(dir, "cid.json")); err == nil {
		t.Error("a failed call was cached")
	}
}

// TestCachedCallSchemaFailure: a strict call that never matched its schema
// comes back as a 200 whose tool input can be cut short. It is asked for once
// more, and never returned or cached.
func TestCachedCallSchemaFailure(t *testing.T) {
	const bad = `{"stop_reason":"schema_enforcement_failed","content":[{"type":"tool_use","name":"t","input":{"action":"inject"}}]}`
	const good = `{"stop_reason":"tool_use","content":[{"type":"tool_use","name":"t","input":{"action":"inject","text":"hi"}}]}`
	tool := Tool{Name: "t", InputSchema: map[string]any{"type": "object", "required": []string{"action", "text"}}}
	for name, c := range map[string]struct {
		replies []string
		wantErr bool
	}{
		"fails twice":       {[]string{bad, bad}, true},
		"second try works":  {[]string{bad, good}, false},
		"cut at max_tokens": {[]string{strings.Replace(bad, stopSchemaFailed, "max_tokens", 1)}, true},
		"field missing":     {[]string{strings.Replace(bad, stopSchemaFailed, "tool_use", 1)}, true},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			withFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(c.replies[min(calls, len(c.replies)-1)]))
				calls++
			})
			dir := t.TempDir()
			out, err := CachedCall("k", "claude-sonnet-5-6", "sys", "u", tool, dir, "cid")
			if (err != nil) != c.wantErr {
				t.Fatalf("got %v, %v", out, err)
			}
			if calls != len(c.replies) {
				t.Errorf("%d calls, want %d", calls, len(c.replies))
			}
			_, statErr := os.Stat(filepath.Join(dir, "cid.json"))
			if cached := statErr == nil; cached == c.wantErr {
				t.Errorf("cached = %v", cached)
			}
		})
	}
}

// TestCachedCallDropsPartialCacheEntry: a cut-off reply cached earlier is
// asked for again instead of being served.
func TestCachedCallDropsPartialCacheEntry(t *testing.T) {
	withFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"stop_reason":"tool_use","content":[{"type":"tool_use","name":"t","input":{"action":"ask","text":"which?"}}]}`))
	})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cid.json"), []byte(`{"action":"inject"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tool := Tool{Name: "t", InputSchema: map[string]any{"type": "object", "required": []string{"action", "text"}}}
	out, err := CachedCall("k", "claude-sonnet-5-6", "sys", "u", tool, dir, "cid")
	if err != nil || out["text"] != "which?" {
		t.Fatalf("got %v, %v", out, err)
	}
}

// TestCachedCallStreamingThinkingOff: a model that thinks by default gets
// thinking disabled on the streaming path too, since its forced tool call
// can't run with thinking on.
func TestCachedCallStreamingThinkingOff(t *testing.T) {
	var got map[string]any
	body := buildSSEBody([]string{`{"reply":"ok"}`})
	withFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("content-type", "text/event-stream")
		_, _ = w.Write([]byte(body))
	})
	tool := Tool{Name: "t", InputSchema: map[string]any{"type": "object"}}
	if _, err := CachedCallStreaming("k", "claude-haiku-5-5", "sys", "u", tool, t.TempDir(), "cid", "reply", nil, nil); err != nil {
		t.Fatal(err)
	}
	if th, _ := got["thinking"].(map[string]any); th["type"] != "disabled" {
		t.Errorf("thinking: got %v", got["thinking"])
	}
	if _, err := CachedCallStreaming("k", "claude-sonnet-5-5", "sys", "u", tool, t.TempDir(), "cid", "reply", nil, nil); err == nil {
		t.Error("streaming call on a model without forced tool use should refuse")
	}
}

func TestModelKey(t *testing.T) {
	if got := modelKey("p", "claude-haiku-4-5", legacyHaiku); got != "p" {
		t.Errorf("legacy model changed its key: %q", got)
	}
	if got := modelKey("p", "claude-haiku-5-5", legacyHaiku); got != "p@claude-haiku-5-5" {
		t.Errorf("new model shares a key: %q", got)
	}
}
