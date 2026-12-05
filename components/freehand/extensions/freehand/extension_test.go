// SPDX-License-Identifier: MIT

package freehand_test

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
	freehand "github.com/Pi-in-Go/pig-freehand/components/freehand/extensions/freehand"
)

// ── Wire-level fake PiG host (following Pi-in-Go/pig-rex test pattern) ───────

type wireEnvelope struct {
	Type     string        `json:"type"`
	ID       string        `json:"id,omitempty"`
	Register *wireRegister `json:"register,omitempty"`
	Response *wireResponse `json:"response,omitempty"`
	Call     *wireCall     `json:"call,omitempty"`
}

type wireRegister struct {
	Name     string `json:"name"`
	Handlers []struct {
		Event     string `json:"event"`
		HandlerID int    `json:"handler_id"`
	} `json:"handlers"`
	Tools    []json.RawMessage `json:"tools"`
	Commands []json.RawMessage `json:"commands"`
}

type wireResponse struct {
	Result map[string]any `json:"result,omitempty"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type wireCall struct {
	Method string          `json:"method"`
	Args   json.RawMessage `json:"args"`
}

type fakeHost struct {
	t        *testing.T
	nc       net.Conn
	cwd      string
	register wireRegister
	runDone  chan error

	writeMu  sync.Mutex
	mu       sync.Mutex
	pending  map[string]chan *wireResponse
	nextID   int
	handlers map[string]int

	activeTools []string
	statuses    map[string]string
	notices     []string
}

func startHost(t *testing.T, ext *sdk.Extension, cwd string) *fakeHost {
	t.Helper()
	hostSide, extSide := net.Pipe()
	h := &fakeHost{
		t:        t,
		nc:       hostSide,
		cwd:      cwd,
		runDone:  make(chan error, 1),
		pending:  map[string]chan *wireResponse{},
		handlers: map[string]int{},
		statuses: map[string]string{},
	}
	go func() { h.runDone <- ext.RunWithConn(extSide) }()

	reg := h.readFrame()
	if reg.Type != "register" || reg.Register == nil {
		t.Fatalf("expected register frame, got %+v", reg)
	}
	h.register = *reg.Register
	for _, handler := range h.register.Handlers {
		h.handlers[handler.Event] = handler.HandlerID
	}
	h.write(map[string]any{
		"type": "ready",
		"ready": map[string]any{
			"cwd":   cwd,
			"mode":  "interactive",
			"width": 100,
			"state": map[string]any{
				"model": map[string]any{
					"id":       "claude-opus-5-5",
					"provider": "anthropic",
				},
			},
		},
	})
	go h.serve()
	t.Cleanup(h.stop)
	return h
}

func (h *fakeHost) readFrame() wireEnvelope {
	var hdr [4]byte
	if _, err := io.ReadFull(h.nc, hdr[:]); err != nil {
		h.t.Fatalf("read header: %v", err)
	}
	buf := make([]byte, binary.BigEndian.Uint32(hdr[:]))
	if _, err := io.ReadFull(h.nc, buf); err != nil {
		h.t.Fatalf("read frame: %v", err)
	}
	var env wireEnvelope
	if err := json.Unmarshal(buf, &env); err != nil {
		h.t.Fatalf("unmarshal frame %s: %v", buf, err)
	}
	return env
}

func (h *fakeHost) write(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		h.t.Errorf("marshal: %v", err)
		return
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(data)))
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	_, _ = h.nc.Write(hdr[:])
	_, _ = h.nc.Write(data)
}

func (h *fakeHost) serve() {
	for {
		var hdr [4]byte
		if _, err := io.ReadFull(h.nc, hdr[:]); err != nil {
			return
		}
		buf := make([]byte, binary.BigEndian.Uint32(hdr[:]))
		if _, err := io.ReadFull(h.nc, buf); err != nil {
			return
		}
		var env wireEnvelope
		if err := json.Unmarshal(buf, &env); err != nil {
			return
		}
		switch env.Type {
		case "response":
			h.mu.Lock()
			ch := h.pending[env.ID]
			delete(h.pending, env.ID)
			h.mu.Unlock()
			if ch != nil {
				ch <- env.Response
			}
		case "call":
			h.handleHostCall(env.ID, env.Call)
		}
	}
}

func (h *fakeHost) handleHostCall(id string, call *wireCall) {
	if call == nil {
		return
	}
	var args map[string]any
	_ = json.Unmarshal(call.Args, &args)

	var result any = map[string]any{}
	switch call.Method {
	case "sessionRead":
		if args["method"] == "getBranch" {
			result = []any{}
		}
	case "setActiveTools":
		if rawTools, ok := args["tools"].([]any); ok {
			tools := make([]string, 0, len(rawTools))
			for _, item := range rawTools {
				if s, ok := item.(string); ok {
					tools = append(tools, s)
				}
			}
			h.mu.Lock()
			h.activeTools = tools
			h.mu.Unlock()
		}
	case "setStatus", "ui.setStatus":
		key, _ := args["key"].(string)
		text, _ := args["text"].(string)
		h.mu.Lock()
		h.statuses[key] = text
		h.mu.Unlock()
	case "clearStatus", "ui.clearStatus":
		key, _ := args["key"].(string)
		h.mu.Lock()
		delete(h.statuses, key)
		h.mu.Unlock()
	case "notify", "ui.notify":
		msg, _ := args["message"].(string)
		h.mu.Lock()
		h.notices = append(h.notices, msg)
		h.mu.Unlock()
	case "getContextUsage":
		result = map[string]any{
			"tokens":        1200,
			"contextWindow": 200000,
			"percent":       0.6,
		}
	}
	if id != "" {
		h.write(map[string]any{
			"type":        "call_result",
			"id":          id,
			"call_result": map[string]any{"result": result},
		})
	}
}

func (h *fakeHost) request(req map[string]any) *wireResponse {
	h.mu.Lock()
	h.nextID++
	id := "req-" + time.Now().Format("150405.000000") + "-" + string(rune('a'+(h.nextID%26)))
	ch := make(chan *wireResponse, 1)
	h.pending[id] = ch
	h.mu.Unlock()

	h.write(map[string]any{
		"type":    "request",
		"id":      id,
		"request": req,
	})
	select {
	case resp := <-ch:
		return resp
	case <-time.After(10 * time.Second):
		h.t.Fatalf("timed out waiting for response to %v", req)
		return nil
	}
}

func (h *fakeHost) emit(event string, args map[string]any) *wireResponse {
	hid, ok := h.handlers[event]
	if !ok {
		h.t.Fatalf("no handler registered for event %q", event)
	}
	return h.request(map[string]any{
		"method":     "event",
		"event":      event,
		"handler_id": hid,
		"args":       args,
	})
}

func (h *fakeHost) execTool(name string, params map[string]any) *wireResponse {
	return h.request(map[string]any{
		"method": "tool_call",
		"tool":   name,
		"args":   params,
	})
}

func (h *fakeHost) execCommand(name, args string) *wireResponse {
	return h.request(map[string]any{
		"method": "command",
		"tool":   name,
		"args":   args,
	})
}

func (h *fakeHost) stop() {
	_ = h.emit(sdk.EventSessionShutdown, map[string]any{})
	h.write(map[string]any{"type": "shutdown"})
	_ = h.nc.Close()
	select {
	case <-h.runDone:
	case <-time.After(2 * time.Second):
	}
}

// ── Tests ────────────────────────────────────────────────────────────────────

func scratchTranscript(t *testing.T, root string) string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "session-*", "transcript.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("expected exactly one scratch transcript, found %v (%v)", files, err)
	}
	return files[0]
}

func TestRegistrationSingleBashToolAndHandlers(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, ".freehand")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	if h.register.Name != "freehand" {
		t.Fatalf("expected extension name freehand, got %q", h.register.Name)
	}
	if len(h.register.Tools) != 1 {
		t.Fatalf("expected exactly 1 tool (bash), got %d", len(h.register.Tools))
	}
	var tool struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(h.register.Tools[0], &tool); err != nil {
		t.Fatalf("unmarshal tool: %v", err)
	}
	if tool.Name != "bash" {
		t.Fatalf("expected single tool named bash, got %q", tool.Name)
	}

	// Emit session_start and verify active tools restricted to ["bash"].
	resp := h.emit(sdk.EventSessionStart, map[string]any{})
	if resp.Error != nil {
		t.Fatalf("session_start error: %+v", resp.Error)
	}
	h.mu.Lock()
	active := append([]string(nil), h.activeTools...)
	h.mu.Unlock()
	if len(active) != 1 || active[0] != "bash" {
		t.Fatalf("expected active tools [bash], got %v", active)
	}
}

func TestSystemPromptVerbatimAndCompactionCancelled(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})

	// Verify auto-compaction is cancelled (A3).
	compactResp := h.emit(sdk.EventSessionBeforeCompact, map[string]any{})
	if compactResp.Error != nil {
		t.Fatalf("session_before_compact error: %+v", compactResp.Error)
	}
	if cancel, _ := compactResp.Result["cancel"].(bool); !cancel {
		t.Fatalf("expected session_before_compact to return cancel=true, got %+v", compactResp.Result)
	}

	// Verify system prompt matches verbatim Appendix B prompt (A1).
	basResp := h.emit(sdk.EventBeforeAgentStart, map[string]any{
		"prompt":       "solve task",
		"systemPrompt": "old default prompt",
		"systemPromptOptions": map[string]any{
			"customPrompt": "old",
			"sections":     map[string]any{"guidelines": "use read tool"},
		},
	})
	if basResp.Error != nil {
		t.Fatalf("before_agent_start error: %+v", basResp.Error)
	}

	// PiG SDK wraps before_agent_start replies in _pigPromptOptions + _pigPromptResult.
	promptOpts, _ := basResp.Result["_pigPromptOptions"].(map[string]any)
	promptResult, _ := basResp.Result["_pigPromptResult"].(map[string]any)
	customPrompt, _ := promptOpts["customPrompt"].(string)
	directPrompt, _ := promptResult["systemPrompt"].(string)

	wantPath := scratchTranscript(t, sessionDir)
	for label, sp := range map[string]string{"customPrompt": customPrompt, "systemPrompt": directPrompt} {
		if !strings.Contains(sp, "Nothing else is decided for you.") {
			t.Fatalf("%s missing core Freehand statement: %q", label, sp)
		}
		if !strings.Contains(sp, wantPath) {
			t.Fatalf("%s missing transcript path %q: %q", label, wantPath, sp)
		}
		if !strings.Contains(sp, `"type":"image","mimeType":"image/png","data":"<base64>"`) {
			t.Fatalf("%s missing PiG image block: %q", label, sp)
		}
	}
	if sections, ok := basResp.Result["_pigPromptSections"].(map[string]any); ok && len(sections) != 0 {
		t.Fatalf("expected preset sections to be cleared, got %+v", sections)
	}
}

func TestBashToolExecutionTimeoutAndStatusFooter(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	t0 := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	now := t0
	ext := freehand.NewForTest(func() time.Time { return now }, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	_ = h.emit(sdk.EventTurnStart, map[string]any{})
	_ = h.emit(sdk.EventMessageEnd, map[string]any{
		"message": map[string]any{
			"role":  "assistant",
			"model": "claude-opus-5-5",
			"usage": map[string]any{
				"input":     10000,
				"cacheRead": 2000,
				"output":    500,
			},
		},
	})
	now = t0.Add(90 * time.Second)

	// 1. Normal bash command.
	resp := h.execTool("bash", map[string]any{
		"command": "echo 'hello freehand'",
	})
	if resp.Error != nil {
		t.Fatalf("bash tool error: %+v", resp.Error)
	}
	content := extractToolText(resp.Result)
	if !strings.Contains(content, "hello freehand") {
		t.Fatalf("expected command output in result, got: %q", content)
	}
	if !strings.Contains(content, "[exit code: 0]") {
		t.Fatalf("expected exit code 0 in result, got: %q", content)
	}

	// 2. Model-controlled short timeout (1 second) kills sleeping command.
	toResp := h.execTool("bash", map[string]any{
		"command":   "sleep 10",
		"timeout_s": 1,
	})
	if toResp.Error != nil {
		t.Fatalf("bash timeout tool call failed at transport: %+v", toResp.Error)
	}
	toContent := extractToolText(toResp.Result)
	if !strings.Contains(toContent, "[timed out after 1s; process group killed]") {
		t.Fatalf("expected timeout notice, got: %q", toContent)
	}
	if !strings.Contains(toContent, "[exit code: 124]") {
		t.Fatalf("expected exit code 124 on timeout, got: %q", toContent)
	}

	final := map[string]any{"role": "assistant", "content": "done", "stopReason": "stop"}
	history := []any{map[string]any{"role": "user", "content": "task"}, final}
	resp = h.emit(sdk.EventTurnEnd, map[string]any{
		"message": final,
		"context": map[string]any{"contextMessages": history},
	})
	if resp.Error != nil {
		t.Fatalf("turn_end error: %+v", resp.Error)
	}
	raw, err := os.ReadFile(scratchTranscript(t, sessionDir))
	if err != nil {
		t.Fatal(err)
	}
	boundary, _ := resp.Result["_pigBoundaryResult"].(map[string]any)
	entry, _ := json.Marshal(boundary["entries"])
	if strings.Count(string(entry), "[harness] turn 1 |") != 1 ||
		!strings.Contains(string(entry), "1.5 min elapsed") || !strings.Contains(string(raw), `"content": "done"`) {
		t.Fatalf("expected final reply in scratch and one native meter entry, got transcript %s and entries %s", raw, entry)
	}
}

func TestTranscriptSelfManagementAdoptAndRollback(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	_ = h.emit(sdk.EventTurnStart, map[string]any{})

	// Turn 1: initial context writes transcript.json.
	msgs1 := []any{
		map[string]any{"role": "user", "content": "initial task"},
		map[string]any{"role": "assistant", "content": "verbose log output 1"},
	}
	ctxResp1 := h.emit(sdk.EventContext, map[string]any{"messages": msgs1})
	if ctxResp1.Error != nil {
		t.Fatalf("context event 1 error: %+v", ctxResp1.Error)
	}

	transcriptPath := scratchTranscript(t, sessionDir)
	if _, err := os.Stat(transcriptPath); err != nil {
		t.Fatalf("expected transcript.json to exist: %v", err)
	}

	// Model edits transcript.json via bash (prunes old turn + inserts image block).
	edited := map[string]any{
		"items": []any{
			map[string]any{"role": "user", "content": "initial task (pruned)"},
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "image", "mimeType": "image/png", "data": "iVBORw0KGgo="},
				},
			},
		},
	}
	rawEdited, _ := json.MarshalIndent(edited, "", " ")
	if err := os.WriteFile(transcriptPath, rawEdited, 0o644); err != nil {
		t.Fatalf("write edited transcript: %v", err)
	}

	// Next context call has 1 new tail message appended since last write.
	msgs2 := append(append([]any(nil), msgs1...), map[string]any{"role": "toolResult", "content": "latest tool output"})
	ctxResp2 := h.emit(sdk.EventContext, map[string]any{"messages": msgs2})
	if ctxResp2.Error != nil {
		t.Fatalf("context event 2 error: %+v", ctxResp2.Error)
	}
	adopted, ok := ctxResp2.Result["messages"].([]any)
	if !ok {
		t.Fatalf("expected adopted messages in context response, got %+v", ctxResp2.Result)
	}
	if len(adopted) != 4 {
		t.Fatalf("expected 2 edited messages, 1 preserved message, and 1 edit note, got %+v", adopted)
	}

	// Now corrupt transcript.json and verify automatic rollback + [harness] feedback note.
	if err := os.WriteFile(transcriptPath, []byte("{not valid json"), 0o644); err != nil {
		t.Fatalf("write corrupt transcript: %v", err)
	}
	ctxResp3 := h.emit(sdk.EventContext, map[string]any{"messages": msgs2})
	if ctxResp3.Error != nil {
		t.Fatalf("context event 3 error: %+v", ctxResp3.Error)
	}
	// Verify file on disk was automatically reverted to valid JSON.
	revertedRaw, err := os.ReadFile(transcriptPath)
	if err != nil {
		t.Fatalf("read reverted transcript: %v", err)
	}
	var check map[string]any
	if err := json.Unmarshal(revertedRaw, &check); err != nil {
		t.Fatalf("expected reverted transcript.json to be valid JSON, got error: %v", err)
	}

	messages, _ := json.Marshal(ctxResp3.Result["messages"])
	if !strings.Contains(string(messages), "transcript.json could not be loaded") ||
		!strings.Contains(string(messages), "initial task (pruned)") {
		t.Fatalf("expected restored context and rollback warning in next model request, got: %s", messages)
	}
}

func TestFreehandSlashCommand(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	resp := h.execCommand("freehand", "status")
	if resp.Error != nil {
		t.Fatalf("/freehand status error: %+v", resp.Error)
	}
	h.mu.Lock()
	notices := append([]string(nil), h.notices...)
	h.mu.Unlock()
	if len(notices) == 0 || !strings.Contains(notices[0], "[harness] turn 0") {
		t.Fatalf("expected status notice from /freehand status, got %v", notices)
	}
}

func extractToolText(res map[string]any) string {
	if s, ok := res["content"].(string); ok {
		return s
	}
	if blocks, ok := res["content"].([]any); ok {
		var parts []string
		for _, b := range blocks {
			if m, ok := b.(map[string]any); ok {
				if text, ok := m["text"].(string); ok {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func TestTranscriptPrunePersistsAcrossSubsequentTurns(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	_ = h.emit(sdk.EventTurnStart, map[string]any{})

	// Turn 1: host has 3 messages.
	hostMsgs1 := []any{
		map[string]any{"role": "user", "content": "task"},
		map[string]any{"role": "assistant", "content": "old step 1"},
		map[string]any{"role": "toolResult", "content": "huge log 1"},
	}
	_ = h.emit(sdk.EventContext, map[string]any{"messages": hostMsgs1})

	// Model prunes transcript.json down to just the user message.
	transcriptPath := scratchTranscript(t, sessionDir)
	pruned, _ := json.MarshalIndent(map[string]any{"items": []any{hostMsgs1[0]}}, "", " ")
	if err := os.WriteFile(transcriptPath, pruned, 0o644); err != nil {
		t.Fatalf("write pruned transcript: %v", err)
	}

	// Keep the edited message, two new host messages, and the edit note.
	hostMsgs2 := append(append([]any(nil), hostMsgs1...),
		map[string]any{"role": "assistant", "content": "step 2"},
		map[string]any{"role": "toolResult", "content": "ok 2"},
	)
	resp2 := h.emit(sdk.EventContext, map[string]any{"messages": hostMsgs2})
	msgs2, _ := resp2.Result["messages"].([]any)
	if len(msgs2) != 4 {
		t.Fatalf("turn 2: expected 4 messages, got %d", len(msgs2))
	}

	// Append the two new host messages to the edited context.
	hostMsgs3 := append(append([]any(nil), hostMsgs2...),
		map[string]any{"role": "assistant", "content": "step 3"},
		map[string]any{"role": "toolResult", "content": "ok 3"},
	)
	resp3 := h.emit(sdk.EventContext, map[string]any{"messages": hostMsgs3})
	msgs3, _ := resp3.Result["messages"].([]any)
	if len(msgs3) != 6 {
		t.Fatalf("turn 3: expected 6 messages with the pruning applied, got %d", len(msgs3))
	}
}

func TestConfigOverridesAndOutputTruncation(t *testing.T) {
	cwd := t.TempDir()
	sessionDir := filepath.Join(cwd, "fh-session")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgJSON := `{"tool_output_max_chars": 80, "status_line": false}`
	if err := os.WriteFile(filepath.Join(sessionDir, "config.json"), []byte(cfgJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	ext := freehand.NewForTest(time.Now, sessionDir)
	h := startHost(t, ext, cwd)

	_ = h.emit(sdk.EventSessionStart, map[string]any{})
	_ = h.emit(sdk.EventTurnStart, map[string]any{})

	resp := h.execTool("bash", map[string]any{
		"command": "printf 'A%.0s' {1..200}",
	})
	if resp.Error != nil {
		t.Fatalf("bash error: %+v", resp.Error)
	}
	out := extractToolText(resp.Result)
	if !strings.Contains(out, "chars omitted; full output saved to") {
		t.Fatalf("expected middle-truncation notice with saved path, got: %q", out)
	}
	if strings.Contains(out, "[harness] turn") {
		t.Fatalf("expected status_line=false to suppress [harness] footer, got: %q", out)
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(scratchTranscript(t, sessionDir)), "log", "outputs", "turn_*.txt"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected saved full output under log/outputs/, got %v (err=%v)", matches, err)
	}
}
